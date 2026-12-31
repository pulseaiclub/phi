package main

import (
	"bytes"
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/agent/prompt"
	domain "github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/job/jobtest"
	"github.com/pulseaiclub/phi/internal/llm"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/project"
	modelcfg "github.com/pulseaiclub/phi/internal/project/model"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func TestRunLoopTimeoutCancelsLLMRequest(t *testing.T) {
	block := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-block
	}))
	defer server.Close()
	defer close(block)

	sess, err := agent.NewSession(agent.WithCwd(t.TempDir()))
	require.NoError(t, err)
	cfg := domain.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "test"}
	toolList := tools.DefaultTools(nil)
	defs := tooldef.Definitions(toolList)
	system := prompt.Build(sess.Cwd(), nil, false, "", 0, nil)
	engine, err := agent.NewEngine(
		cfg,
		sess,
		llmclient.NewClient(cfg, modelcfg.HooksForConfig(cfg), defs, system),
		agent.NewExecutor(tooldef.NewRegistry(toolList), sess.Cwd()),
	)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	exit := runLoop(ctx, sess, engine, runOptions{prompt: "wait"})

	assert.Equal(t, ExitError, exit)
	assert.Less(t, time.Since(start), time.Second)
}

func TestJSONLEncoderEvents(t *testing.T) {
	var buf bytes.Buffer
	enc := &jsonlEncoder{out: &buf, enabled: true}

	enc.event(session.AssistantMessageUpdate{Message: session.Message{
		ID:    "a1",
		State: session.StateComplete,
		Content: []session.ContentBlock{
			{Type: session.BlockThinking, Text: "thinking…"},
			{Type: session.BlockText, Text: "hello world"},
		},
		Usage: session.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
	}})
	enc.event(session.ToolData{Run: session.ToolRun{
		ToolUseID: "c1", Name: "bash", Status: session.ToolDone, Detail: "echo hi", Output: "hi",
	}})
	enc.event(session.CompactionStarted{})
	enc.doneEvent("sess-1", "/tmp/sess.jsonl", ExitOK)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 4)

	var assistant map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &assistant))
	assert.Equal(t, "assistant", assistant["type"])
	assert.Equal(t, "complete", assistant["state"])
	assert.Equal(t, "hello world", assistant["text"])
	assert.Equal(t, "thinking…", assistant["thinking"])
	usage := assistant["usage"].(map[string]any)
	assert.Equal(t, float64(10), usage["prompt"])
	assert.Equal(t, float64(15), usage["total"])

	var tool map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &tool))
	assert.Equal(t, "tool", tool["type"])
	assert.Equal(t, "c1", tool["toolUseId"])
	assert.Equal(t, "bash", tool["toolName"])
	assert.Equal(t, "done", tool["status"])

	var compaction map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[2]), &compaction))
	assert.Equal(t, "compaction", compaction["type"])
	assert.Equal(t, "started", compaction["phase"])

	var done map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[3]), &done))
	assert.Equal(t, "done", done["type"])
	assert.Equal(t, "sess-1", done["sessionId"])
	assert.Equal(t, float64(ExitOK), done["exitCode"])
}

func TestJSONLEncoderDisabled(t *testing.T) {
	var buf bytes.Buffer
	enc := &jsonlEncoder{out: &buf, enabled: false}
	enc.event(session.ToolData{Run: session.ToolRun{ToolUseID: "c1", Status: session.ToolDone}})
	enc.doneEvent("s", "", ExitOK)
	assert.Empty(t, buf.String())
}

func TestResolveRunModel(t *testing.T) {
	cfg := &project.Config{
		Models: []domain.ModelConfig{
			{Name: "default"},
			{Name: "fast"},
			{Name: "smart"},
		},
		DefaultModel: "default",
	}

	m, err := resolveRunModel(cfg, "")
	require.NoError(t, err)
	assert.Equal(t, "default", m.Name)

	m, err = resolveRunModel(cfg, "smart")
	require.NoError(t, err)
	assert.Equal(t, "smart", m.Name)

	_, err = resolveRunModel(cfg, "missing")
	require.Error(t, err)
	assert.ErrorContains(t, err, `unknown model "missing"`)
	assert.ErrorContains(t, err, "configured models: default, fast, smart")
}

func TestResolveRunModelConfiguredModelWinsOverPHIModel(t *testing.T) {
	cfg := &project.Config{
		Models: []domain.ModelConfig{{
			Name:    "local-default",
			BaseURL: "https://local.example/v1",
		}},
		DefaultModel: "local-default",
	}

	m, err := resolveRunModel(cfg, "local-default")
	require.NoError(t, err)
	assert.Equal(t, "local-default", m.Name)
	assert.Equal(t, "https://local.example/v1", m.BaseURL)
}

func TestSelectBuiltinReadUsesSessionSkillPaths(t *testing.T) {
	root := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo\n---\nselected skill"), 0o600),
	)
	selected, err := selectBuiltinTools("read", nil, t.TempDir(), root)
	require.NoError(t, err)
	require.Len(t, selected, 1)
	res, err := selected[0].Run(t.Context(), json.RawMessage(`{"path":"skills://demo"}`))
	require.NoError(t, err)
	assert.Contains(t, res.Content, "selected skill")
}

func TestSelectBuiltinToolsErrorListsAvailableNames(t *testing.T) {
	_, err := selectBuiltinTools("read,nope,missing", nil)
	require.Error(t, err)
	assert.ErrorContains(t, err, `unknown built-in tools "missing", "nope"`)
	assert.ErrorContains(t, err, "available: "+strings.Join(toolNames(tools.DefaultTools(nil)), ", "))
}

// defsStubClient satisfies llm.ChatClient; the assembly test only observes the
// tool definitions production hands the client.
type defsStubClient struct{}

func (defsStubClient) Stream(_ context.Context, _ []domain.Message) iter.Seq2[domain.StreamEvent, error] {
	return func(func(domain.StreamEvent, error) bool) {}
}

func (defsStubClient) Compact(_ context.Context, _ llm.CompactRequest) (llm.CompactResult, error) {
	return llm.CompactResult{}, nil
}

// The --tools narrowed selection feeds the same production assembly the
// engine ships with, so the advertised definitions must keep the selected
// built-in, drop the rest, and still append the external and agent tools.
func TestSelectedBuiltinToolsStillAppendExternalTools(t *testing.T) {
	selected, err := selectBuiltinTools("read", nil)
	require.NoError(t, err)
	jobs, err := job.New(t.TempDir(), jobtest.Completed("ok", nil))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jobs.Close(t.Context())) })

	var gotDefs []domain.ToolDefinition
	t.Cleanup(modelcfg.ResetModels)
	require.NoError(
		t,
		modelcfg.RegisterChatClient("headless-run", func(defs []domain.ToolDefinition, _ string) llm.ChatClient {
			gotDefs = defs
			return defsStubClient{}
		}),
	)

	sess, err := agent.NewSession(agent.WithCwd(t.TempDir()))
	require.NoError(t, err)
	_, err = agent.NewParentEngine(domain.ModelConfig{Name: "headless-run"}, sess, nil, jobs, selected)
	require.NoError(t, err)

	names := definitionNames(gotDefs)
	assert.Contains(t, names, "read")
	assert.NotContains(t, names, "bash")
	assert.Contains(t, names, "agent_spawn")
}

func definitionNames(defs []domain.ToolDefinition) []string {
	out := make([]string, 0, len(defs))
	for _, def := range defs {
		out = append(out, def.Name)
	}
	return out
}
