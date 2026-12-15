package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func textOnlySSEServer(reply string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := jsonMarshalDelta(reply)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
		_, _ = fmt.Fprint(
			w,
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n",
		)
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
}

func jsonMarshalDelta(content string) string {
	// Keep tiny and stable for tests; escape is enough for plain ASCII replies.
	content = strings.ReplaceAll(content, `\`, `\\`)
	content = strings.ReplaceAll(content, `"`, `\"`)
	content = strings.ReplaceAll(content, "\n", `\n`)
	return `{"choices":[{"delta":{"role":"assistant","content":"` + content + `"}}]}`
}

func TestEngineRunnerAPIErrorFailsJob(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid API key", http.StatusUnauthorized)
	}))
	defer srv.Close()

	updates := make(chan job.Progress, 1)
	mgr, err := agent.NewJobManager(t.TempDir(), map[job.Role]core.ModelConfig{
		job.RoleExplore: {Name: "fake", BaseURL: srv.URL, APIKey: "bad"},
	}, nil, job.WithOnTerminal(func(p job.Progress) { updates <- p }))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	info, err := mgr.Spawn(t.Context(), job.SpawnRequest{Prompt: "fail", WorkDir: t.TempDir()})
	require.NoError(t, err)
	res, err := mgr.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusFailed, res.Info.Status)
	assert.Contains(t, res.Info.Error, "LLM API error (401)")

	select {
	case terminal := <-updates:
		assert.Equal(t, info.ID, terminal.JobID)
		assert.Equal(t, res.Info.Status, terminal.JobStatus)
		assert.Equal(t, res.Info.Error, terminal.Error)
	case <-time.After(time.Second):
		t.Fatal("terminal job update was not published")
	}
}

func TestEngineRunnerViaJobManager(t *testing.T) {
	srv := textOnlySSEServer("explored auth module; see internal/auth/login.go")
	defer srv.Close()

	jobsRoot := t.TempDir()
	workdir := t.TempDir()

	runner := agent.EngineRunner{}
	mgr, err := job.New(jobsRoot, runner, job.WithRoleModels(map[job.Role]core.ModelConfig{
		job.RoleExplore: {Name: "fake", BaseURL: srv.URL, APIKey: "x"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	info, err := mgr.Spawn(t.Context(), job.SpawnRequest{
		Prompt:      "Look at auth",
		Description: "auth explore",
		ParentID:    "parent-sess-1",
		WorkDir:     workdir,
	})
	require.NoError(t, err)
	res, err := mgr.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusCompleted, res.Info.Status)
	assert.Contains(t, res.Summary, "auth module")

	// result.md on disk
	data, err := os.ReadFile(res.Info.ResultPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "login.go")

	// child session persisted under job dir
	sessDir := filepath.Join(res.Info.Dir, "session")
	entries, err := os.ReadDir(sessDir)
	require.NoError(t, err)
	require.NotEmpty(t, entries)

	var jsonl string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			jsonl = filepath.Join(sessDir, e.Name())
			break
		}
	}
	require.NotEmpty(t, jsonl)
	raw, err := os.ReadFile(jsonl)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "parent-sess-1")
	assert.Contains(t, string(raw), "parentSession")

	_, err = session.OpenSession(jsonl)
	require.NoError(t, err)
}

// TestNewEngineRunnerWiresToolsAndExtensions pins that both constructor
// arguments reach the child request: the custom tool list replaces the role
// spec tools, and the extension getter is consulted once per run.
func TestNewEngineRunnerWiresToolsAndExtensions(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", jsonMarshalDelta("probed"))
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	var gotExt atomic.Int32
	runner := agent.NewEngineRunner(
		[]tooldef.Tool{tooldef.NewTool(
			tooldef.WithDefinition(core.ToolDefinition{
				Name:        "probe",
				Description: "probe the child tool list",
				Params:      &core.FunctionParameters{Type: "object"},
			}),
			tooldef.WithRun(func(context.Context, json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{Content: "probe"}, nil
			}),
		)},
		func() extension.Extensions {
			gotExt.Add(1)
			return nil
		},
	)
	mgr, err := job.New(t.TempDir(), runner, job.WithRoleModels(map[job.Role]core.ModelConfig{
		job.RoleExplore: {Name: "fake", BaseURL: srv.URL, APIKey: "x"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	info, err := mgr.Spawn(t.Context(), job.SpawnRequest{Prompt: "probe", WorkDir: t.TempDir()})
	require.NoError(t, err)
	_, err = mgr.Wait(t.Context(), info.ID)
	require.NoError(t, err)

	assert.EqualValues(t, 1, gotExt.Load(), "getter must be consulted once per run")

	mu.Lock()
	raw := strings.Join(bodies, "\n")
	mu.Unlock()
	require.NotEmpty(t, raw)
	assert.Contains(t, raw, `"probe"`, "custom tool must be offered to the child model")
	assert.NotContains(t, raw, `"write"`, "role spec tools must be replaced, not extended")
}

func TestEngineRunnerExplicitPreset(t *testing.T) {
	type request struct {
		GenerationConfig struct {
			ThinkingConfig struct {
				ThinkingBudget *int `json:"thinkingBudget"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	requests := make(chan request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		requests <- body
		assert.Contains(t, r.URL.Path, "opaque-route:streamGenerateContent")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"OK\"}]}}]}\n\n")
	}))
	defer srv.Close()

	runner := agent.EngineRunner{}
	text, err := runner.Run(t.Context(), job.RunEnv{
		Job: job.Meta{Dir: t.TempDir(), WorkDir: t.TempDir(), Prompt: "Reply OK"},
		Model: core.ModelConfig{
			Name: "opaque-route", Preset: "gemini-2.5-pro", API: core.Gemini,
			BaseURL: srv.URL, APIKey: "test",
			Think: core.ThinkConfig{Enabled: true, Mode: core.Low},
		},
		Log: func(string) {},
	})
	require.NoError(t, err)
	assert.Equal(t, "OK", text)
	select {
	case body := <-requests:
		require.NotNil(t, body.GenerationConfig.ThinkingConfig.ThinkingBudget)
		assert.Equal(t, 2048, *body.GenerationConfig.ThinkingConfig.ThinkingBudget)
	default:
		assert.Fail(t, "child engine did not send a request")
	}
}

func TestEngineRunnerCancel(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-block // never stream until cancelled path abandons request
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	defer close(block)

	runner := agent.EngineRunner{}
	mgr, err := job.New(t.TempDir(), runner, job.WithRoleModels(map[job.Role]core.ModelConfig{
		job.RoleExplore: {Name: "fake", BaseURL: srv.URL, APIKey: "x"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	info, err := mgr.Spawn(t.Context(), job.SpawnRequest{
		Prompt:  "hang",
		WorkDir: t.TempDir(),
	})
	require.NoError(t, err)

	require.NoError(t, mgr.Cancel(t.Context(), info.ID))
	res, err := mgr.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusCancelled, res.Info.Status)
}

// childRequest is the slice of a chat-completion body this test inspects.
type childRequest struct {
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

// TestEngineRunnerChildUsesItsOwnWorkdir pins PP-03 end to end: the request a
// sub-agent sends must carry the instructions and cwd of its own workdir, not
// the ones of the process that spawned it.
func TestEngineRunnerChildUsesItsOwnWorkdir(t *testing.T) {
	var mu sync.Mutex
	var bodies []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", jsonMarshalDelta("recon done"))
		_, _ = fmt.Fprint(
			w,
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n",
		)
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o755))
	workdir := filepath.Join(root, "pkg")
	require.NoError(t, os.Mkdir(workdir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("child-workdir-rule"), 0o644))

	mgr, err := job.New(t.TempDir(), agent.EngineRunner{}, job.WithRoleModels(map[job.Role]core.ModelConfig{
		job.RoleExplore: {Name: "fake", BaseURL: srv.URL, APIKey: "x"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	info, err := mgr.Spawn(t.Context(), job.SpawnRequest{Prompt: "recon", WorkDir: workdir})
	require.NoError(t, err)
	_, err = mgr.Wait(t.Context(), info.ID)
	require.NoError(t, err)

	mu.Lock()
	raw := append([]string(nil), bodies...)
	mu.Unlock()
	require.NotEmpty(t, raw, "child engine should have issued a request")

	// Assert on the decoded prompt, never on the raw body: the wire format
	// escapes every backslash, so a path substring check against it passes on
	// POSIX and silently fails on Windows.
	system := childSystemPrompt(t, raw)
	require.NotEmpty(t, system, "child request should carry a system prompt")

	assert.Contains(t, system, "child-workdir-rule", "child must load the AGENTS.md of its workdir")
	assert.Contains(t, system, "- Current directory: "+workdir)
	assert.Contains(t, system, "- Workspace: "+root)

	processCwd, err := os.Getwd()
	require.NoError(t, err)
	assert.NotContains(t, system, "- Current directory: "+processCwd,
		"child must not report the parent process cwd")
}

// childSystemPrompt concatenates the system message of every captured request.
func childSystemPrompt(t *testing.T, bodies []string) string {
	t.Helper()
	var system strings.Builder
	for _, body := range bodies {
		var req childRequest
		require.NoError(t, json.Unmarshal([]byte(body), &req))
		for _, m := range req.Messages {
			if m.Role == "system" {
				system.WriteString(m.Content)
			}
		}
	}
	return system.String()
}

// BenchmarkSubagentJob measures the local cost of a whole sub-agent job —
// spawn, streamed tool rounds through a stub registry, persisted child
// session, event log, result write, wait — against an in-process SSE server,
// so LLM latency stays out of the numbers. It guards the orchestration hot
// path: syscalls and per-delta rebuilds show up here before they show up in
// real runs drowned in API time.
func BenchmarkSubagentJob(b *testing.B) {
	for _, tc := range []struct {
		name   string
		rounds int
	}{
		{name: "turn1", rounds: 1},
		{name: "rounds10", rounds: 10},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var streamHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if int(streamHits.Add(1)) < tc.rounds {
					_, _ = fmt.Fprint(w, benchToolCallChunk("grep", `{"pattern":"loop"}`), "\ndata: [DONE]\n\n")
					return
				}
				// The final turn streams a realistically sized summary.
				for range 200 {
					_, _ = fmt.Fprint(w, "data: ", benchTextChunk("chunk"), "\n\n")
				}
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer srv.Close()

			workDir := b.TempDir()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				streamHits.Store(0)
				mgr, err := job.New(b.TempDir(), agent.NewEngineRunner(benchStubTools(), nil),
					job.WithRoleModels(map[job.Role]core.ModelConfig{
						job.RoleExplore: {Name: "fake", BaseURL: srv.URL, APIKey: "x"},
					}))
				requireNoErrorTB(b, err)
				b.StartTimer()

				info, err := mgr.Spawn(b.Context(), job.SpawnRequest{
					Prompt:  "recon the engine",
					Role:    job.RoleExplore,
					WorkDir: workDir,
				})
				requireNoErrorTB(b, err)
				res, err := mgr.Wait(b.Context(), info.ID)
				requireNoErrorTB(b, err)
				if res.Info.Status != job.StatusCompleted {
					b.Fatalf("job ended %s: %s", res.Info.Status, res.Info.Error)
				}

				b.StopTimer()
				_ = mgr.Close(b.Context())
			}
		})
	}
}

func requireNoErrorTB(b *testing.B, err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
}

// benchStubTools stand in for the read-only recon set: cheap, deterministic,
// and marked Readable so the executor takes the concurrent batch path.
func benchStubTools() []tooldef.Tool {
	stub := func(name, body string) tooldef.Tool {
		return tooldef.Tool{
			Definition: core.ToolDefinition{
				Name: name, Description: name, Readable: true,
				Params: &core.FunctionParameters{Type: "object"},
			},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{Content: body, Detail: name + " ok"}, nil
			},
		}
	}
	return []tooldef.Tool{
		stub("grep", strings.Repeat("match\n", 80)),
		stub("read", strings.Repeat("line\n", 120)),
	}
}

func benchTextChunk(content string) string {
	return benchChunk(fmt.Sprintf(`{"choices":[{"delta":{"role":"assistant","content":%s}}]}`, strconv.Quote(content)))
}

func benchToolCallChunk(name, args string) string {
	return benchChunk(fmt.Sprintf(
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":%s,"arguments":%s}}]}}]}`,
		strconv.Quote(name),
		strconv.Quote(args),
	))
}

func benchChunk(payload string) string {
	return "data: " + payload
}
