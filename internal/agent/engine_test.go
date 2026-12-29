package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/core"
	extcore "github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/job/jobtest"
	"github.com/pulseaiclub/phi/internal/llm"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/llm/openai"
	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// compactionSeed is one seeded turn's content, about 12k estimated tokens (4
// chars per token). Two of them exceed the default keepRecentTokens (20k), so
// force-compact finds an older prefix to summarize.
var compactionSeed = strings.Repeat("x", 12000*4)

func TestPendingSkillsInstructionAdvertisesURL(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "SKILL.md")
	require.NoError(
		t,
		os.WriteFile(file, []byte("---\nname: Manual Skill\ndisable-model-invocation: true\n---\n"), 0o600),
	)

	got := pendingSkillsInstruction([]string{root}, []string{"manual skill"})
	assert.Contains(t, got, "skills://Manual%20Skill")
	assert.NotContains(t, got, file)
}

func newLoopEngine(
	t *testing.T,
	cfg core.ModelConfig,
	sess *Session,
	client llm.ChatClient,
	tools ...tooldef.Tool,
) *Engine {
	t.Helper()
	executor := NewExecutor(tooldef.NewRegistry(tools), sess.Cwd(), nil)
	engine, err := NewEngine(cfg, sess, client, executor)
	require.NoError(t, err)
	return engine
}

func newHTTPLoopEngine(t *testing.T, cfg core.ModelConfig, sess *Session, tools ...tooldef.Tool) *Engine {
	t.Helper()
	client := llmclient.NewClient(cfg, llmclient.Hooks{}, tooldef.Definitions(tools), "")
	return newLoopEngine(t, cfg, sess, client, tools...)
}

// sseToolCallChunk encodes one SSE data line carrying a full tool-call delta.
func sseToolCallChunk(id, name, args string) string {
	payload, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"delta": map[string]any{
				"role":    "assistant",
				"content": "",
				"tool_calls": []any{map[string]any{
					"index":    0,
					"id":       id,
					"type":     "function",
					"function": map[string]any{"name": name, "arguments": args},
				}},
			},
		}},
	})
	if err != nil {
		panic(err)
	}
	return "data: " + string(payload) + "\n\n"
}

func sseTextChunk(text string) string {
	payload, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"delta": map[string]any{
				"role":    "assistant",
				"content": text,
			},
		}},
	})
	if err != nil {
		panic(err)
	}
	return "data: " + string(payload) + "\n\n"
}

func countingTool(runs *atomic.Int32) tooldef.Tool {
	return tooldef.Tool{
		Definition: core.ToolDefinition{
			Name:        "count",
			Description: "count tool executions",
			Params:      &core.FunctionParameters{Type: "object"},
		},
		Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
			runs.Add(1)
			return tooldef.Result{Content: "ok"}, nil
		},
	}
}

// overflowThenOKServer fails the first streaming chat with a context overflow,
// serves a non-stream compact summary, then streams a final text reply.
func overflowThenOKServer(streamHits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			n := streamHits.Add(1)
			if n == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"prompt is too long: 210000 > 200000 tokens"}}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, sseTextChunk("recovered"))
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		// Compaction Compact() is non-streaming chat.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"role": "assistant", "content": "prior work summarized"},
			}},
		})
	}))
}

// The summary request is capped by the model's own output limit, clamped to
// the window, so a reasoning model has room for both thinking and the summary.
func TestRunCompactUsesModelOutputLimit(t *testing.T) {
	for _, tc := range []struct {
		name          string
		maxTokens     int
		contextWindow int
		wantAtMost    float64
		wantExact     bool
	}{
		{name: "model limit reaches the request", maxTokens: 128_000, contextWindow: 1_000_000, wantAtMost: 128_000, wantExact: true},
		{name: "small window clamps it", maxTokens: 128_000, contextWindow: 60_000, wantAtMost: 60_000 - 4096},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var compactMaxTokens float64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				compactMaxTokens, _ = body["max_tokens"].(float64)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"message":       map[string]any{"role": "assistant", "content": "prior work summarized"},
						"finish_reason": "stop",
					}},
				})
			}))
			defer server.Close()

			sess, err := NewSession(WithCwd(t.TempDir()))
			require.NoError(t, err)
			require.NoError(t, sess.Append(
				core.Message{Role: core.RoleUser, Content: compactionSeed},
				core.Message{Role: core.RoleAssistant, Content: compactionSeed},
				core.Message{Role: core.RoleUser, Content: compactionSeed},
			))
			cfg := core.ModelConfig{
				Name: "fake", BaseURL: server.URL, APIKey: "x",
				ContextWindow: tc.contextWindow, MaxTokens: tc.maxTokens,
			}
			engine := newHTTPLoopEngine(t, cfg, sess)

			did, err := engine.compactNow(
				t.Context(),
				func(session.Event, error) bool { return true },
				CompactAuto,
			)
			require.NoError(t, err)
			require.True(t, did)
			if tc.wantExact {
				require.InDelta(t, tc.wantAtMost, compactMaxTokens, 0.5)
				return
			}
			require.Positive(t, compactMaxTokens)
			require.Less(t, compactMaxTokens, tc.wantAtMost, "the prompt's share of the window is taken off")
		})
	}
}

func TestLoopOverflowCompactsAndRetries(t *testing.T) {
	var streamHits atomic.Int32
	server := overflowThenOKServer(&streamHits)
	defer server.Close()

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	// Seed a history larger than force-compact's budget (default
	// keepRecentTokens is 20k). The cut weighs message size, not the reported
	// usage, so the content has to be big: the last two messages alone must
	// exceed the budget, leaving an older prefix to summarize.
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 12000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 24000}},
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 36000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 50000}},
	))

	cfg := core.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "x", ContextWindow: 200_000}
	engine := newHTTPLoopEngine(t, cfg, sess)

	var lastErr error
	var finalText string
	var sawCompact bool
	for ev, err := range engine.Loop(t.Context(), "continue", LoopOpts{}) {
		if err != nil {
			lastErr = err
			break
		}
		switch e := ev.(type) {
		case session.CompactionStarted:
			sawCompact = true
		case session.AssistantMessageUpdate:
			if e.Message.State == session.StateComplete {
				finalText = e.Message.FlatText()
			}
		}
	}
	require.NoError(t, lastErr)
	require.True(t, sawCompact, "expected overflow path to emit CompactionStarted")
	require.Equal(t, int32(2), streamHits.Load(), "overflow then one retry stream")
	require.Equal(t, "recovered", finalText)
}

func TestLoopOverflowFailsClosedAfterOneRetry(t *testing.T) {
	var streamHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			streamHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"prompt is too long: 210000 > 200000 tokens"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"role": "assistant", "content": "summary"},
			}},
		})
	}))
	defer server.Close()

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 12000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 24000}},
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 36000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 50000}},
	))

	cfg := core.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "x", ContextWindow: 200_000}
	engine := newHTTPLoopEngine(t, cfg, sess)

	var lastErr error
	for ev, err := range engine.Loop(t.Context(), "continue", LoopOpts{}) {
		_ = ev
		if err != nil {
			lastErr = err
			break
		}
	}
	require.Error(t, lastErr)
	require.True(t, llm.IsContextOverflow(lastErr))
	require.Equal(t, int32(2), streamHits.Load(), "one recovery attempt then fail")
}

// A summary that stopped at the output cap is incomplete. It must not become
// the session checkpoint: the loop surfaces the original overflow and the
// history stays where it was.
func TestLoopOverflowRejectsCappedSummary(t *testing.T) {
	var streamHits atomic.Int32
	var compactMaxTokens float64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			streamHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"prompt is too long: 210000 > 200000 tokens"}}`))
			return
		}
		compactMaxTokens, _ = body["max_tokens"].(float64)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message":       map[string]any{"role": "assistant", "content": "truncated summary"},
				"finish_reason": "length",
			}},
		})
	}))
	defer server.Close()

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 12000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 24000}},
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 36000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 50000}},
	))

	cfg := core.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "x", ContextWindow: 200_000}
	engine := newHTTPLoopEngine(t, cfg, sess)

	var lastErr error
	var sawFailure bool
	for ev, err := range engine.Loop(t.Context(), "continue", LoopOpts{}) {
		if err != nil {
			lastErr = err
			break
		}
		if e, ok := ev.(session.CompactionComplete); ok && e.Failed {
			sawFailure = true
		}
	}

	require.True(t, sawFailure, "a capped summary must report a failed compaction")
	require.Error(t, lastErr)
	require.True(t, llm.IsContextOverflow(lastErr), "the original overflow still classifies as overflow")
	require.ErrorContains(t, lastErr, "token cap", "the error says why recovery failed")
	require.Equal(t, int32(1), streamHits.Load(), "no retry on a failed compact")
	// No preset and no max_tokens: the summary uses the default output cap.
	require.InDelta(t, 16384, compactMaxTokens, 0.5)
	for _, entry := range sess.PathEntries() {
		require.NotEqual(t, session.EntryCompaction, entry.GetType(), "no checkpoint was persisted")
	}
}

// A blank summary is as useless as a capped one. It must not become the
// session checkpoint: the loop surfaces the original overflow and the history
// stays where it was.
func TestLoopOverflowRejectsBlankSummary(t *testing.T) {
	var streamHits atomic.Int32
	var compactMaxTokens float64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			streamHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"prompt is too long: 210000 > 200000 tokens"}}`))
			return
		}
		compactMaxTokens, _ = body["max_tokens"].(float64)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message":       map[string]any{"role": "assistant", "content": "  \n"},
				"finish_reason": "stop",
			}},
		})
	}))
	defer server.Close()

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 12000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 24000}},
		core.Message{Role: core.RoleUser, Content: compactionSeed, Usage: core.Usage{TotalTokens: 36000}},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed, Usage: core.Usage{TotalTokens: 50000}},
	))

	cfg := core.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "x", ContextWindow: 200_000}
	engine := newHTTPLoopEngine(t, cfg, sess)

	var lastErr error
	var sawFailure bool
	for ev, err := range engine.Loop(t.Context(), "continue", LoopOpts{}) {
		if err != nil {
			lastErr = err
			break
		}
		if e, ok := ev.(session.CompactionComplete); ok && e.Failed {
			sawFailure = true
		}
	}

	require.True(t, sawFailure, "a blank summary must report a failed compaction")
	require.Error(t, lastErr)
	require.True(t, llm.IsContextOverflow(lastErr), "the original overflow still classifies as overflow")
	require.ErrorContains(t, lastErr, "empty summary", "the error says why recovery failed")
	require.Equal(t, int32(1), streamHits.Load(), "no retry on a failed compact")
	require.InDelta(t, 16384, compactMaxTokens, 0.5)
	for _, entry := range sess.PathEntries() {
		require.NotEqual(t, session.EntryCompaction, entry.GetType(), "no checkpoint was persisted")
	}
}

// stubChatClient supplies deterministic streams and records the context sent to
// each request. Compact is unused by these loop tests.
type stubChatClient struct {
	streams []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]
	calls   [][]core.Message
}

func (c *stubChatClient) Stream(ctx context.Context, messages []core.Message) iter.Seq2[core.StreamEvent, error] {
	c.calls = append(c.calls, append([]core.Message(nil), messages...))
	stream := c.streams[0]
	c.streams = c.streams[1:]
	return stream(ctx, messages)
}

func (*stubChatClient) Compact(context.Context, llm.CompactRequest) (llm.CompactResult, error) {
	return llm.CompactResult{}, errors.New("stubChatClient: Compact is not used")
}

func stubMessageStream(message core.Message) func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error] {
	return func(_ context.Context, _ []core.Message) iter.Seq2[core.StreamEvent, error] {
		return func(yield func(core.StreamEvent, error) bool) {
			yield(core.StreamEvent{Type: core.StreamEventTypeDone, Final: &message}, nil)
		}
	}
}

func stubErrorStream(err error) func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error] {
	return func(_ context.Context, _ []core.Message) iter.Seq2[core.StreamEvent, error] {
		return func(yield func(core.StreamEvent, error) bool) {
			yield(core.StreamEvent{}, err)
		}
	}
}

func runLoop(t *testing.T, engine *Engine, ctx context.Context, prompt string, opts LoopOpts) error {
	t.Helper()
	for _, err := range engine.Loop(ctx, prompt, opts) {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestLoopResumeDoesNotAppendUserMessage(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	client := &stubChatClient{streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
		stubErrorStream(errors.New("first attempt failed")),
		stubMessageStream(core.Message{Role: core.RoleAssistant, Content: "recovered"}),
	}}
	engine := newLoopEngine(t, core.ModelConfig{Name: "stub"}, sess, client)

	var appended int
	require.ErrorContains(t, runLoop(t, engine, t.Context(), "try this", LoopOpts{
		OnPromptAppended: func() { appended++ },
	}), "first attempt failed")
	require.Equal(t, 1, appended)
	require.NoError(t, runLoop(t, engine, t.Context(), "try this", LoopOpts{
		Resume:           true,
		OnPromptAppended: func() { appended++ },
	}))
	require.Equal(t, 1, appended, "resume must not call the append callback")

	messages := sess.BuildContext()
	var users int
	for _, message := range messages {
		if message.Role == core.RoleUser {
			users++
		}
	}
	require.Equal(t, 1, users)
	require.Equal(t, "try this", messages[0].Content)
	require.Len(t, client.calls, 2)
	require.Equal(t, messages[:1], client.calls[1])
}

func TestLoopToolControl(t *testing.T) {
	for _, tc := range []struct {
		name          string
		toolErr       error
		callback      bool
		wantRequests  int
		wantCallbacks int
	}{
		{"successful handoff", nil, true, 1, 1},
		{"no callback still stops", nil, false, 1, 0},
		{"tool error ignores control", errors.New("failed to save"), true, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess, err := NewSession(WithCwd(t.TempDir()))
			require.NoError(t, err)
			control := tooldef.Control{Kind: "review", Values: map[string]string{"id": "1"}}
			tool := tooldef.Tool{
				Definition: core.ToolDefinition{Name: "request"},
				Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
					return tooldef.Result{Content: "saved", Control: &control}, tc.toolErr
				},
			}
			client := &stubChatClient{
				streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
					stubMessageStream(core.Message{
						Role: core.RoleAssistant,
						ToolCalls: []core.ToolCall{
							{ID: "call_1", Type: "function", Function: core.Function{Name: "request", Arguments: `{}`}},
						},
					}),
					stubMessageStream(core.Message{Role: core.RoleAssistant, Content: "done"}),
				},
			}
			engine := newLoopEngine(t, core.ModelConfig{Name: "stub"}, sess, client, tool)
			var opts LoopOpts
			callbacks := 0
			if tc.callback {
				opts.OnControl = func(got tooldef.Control) {
					callbacks++
					assert.Equal(t, control, got)
					got.Values["id"] = "changed"
					messages := sess.BuildContext()
					require.Len(t, messages, 3)
					assert.Equal(t, core.RoleTool, messages[2].Role)
					assert.Equal(t, "saved", messages[2].Content)
				}
			}
			require.NoError(t, runLoop(t, engine, t.Context(), "run it", opts))
			assert.Len(t, client.calls, tc.wantRequests)
			assert.Equal(t, tc.wantCallbacks, callbacks)
			assert.Equal(t, "1", control.Values["id"])
		})
	}
}

func TestLoopResumeReusesCompletedToolResult(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	var runs atomic.Int32
	client := &stubChatClient{streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
		stubMessageStream(core.Message{
			Role: core.RoleAssistant,
			ToolCalls: []core.ToolCall{
				{ID: "call_1", Type: "function", Function: core.Function{Name: "count", Arguments: `{}`}},
			},
		}),
		stubErrorStream(errors.New("second attempt failed")),
		stubMessageStream(core.Message{Role: core.RoleAssistant, Content: "recovered"}),
	}}
	engine := newLoopEngine(t, core.ModelConfig{Name: "stub"}, sess, client, countingTool(&runs))

	require.ErrorContains(t, runLoop(t, engine, t.Context(), "run it", LoopOpts{}), "second attempt failed")
	require.NoError(t, runLoop(t, engine, t.Context(), "run it", LoopOpts{Resume: true}))
	require.Equal(t, int32(1), runs.Load(), "resume must not replay the completed tool call")

	messages := sess.BuildContext()
	require.Len(t, messages, 4)
	require.Equal(t, core.RoleUser, messages[0].Role)
	require.Equal(t, core.RoleAssistant, messages[1].Role)
	require.Equal(t, core.RoleTool, messages[2].Role)
	require.Equal(t, "ok", messages[2].Content)
	require.Equal(t, core.RoleAssistant, messages[3].Role)
	require.Len(t, client.calls, 3)
	require.Equal(t, messages[:3], client.calls[2])
}

// The request-start event is what keeps the UI's waiting indicator alive over
// the gap between the last tool result and the next first token. Every request
// must announce itself — round two of a turn included.
func TestLoopAnnouncesEachRequestStart(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	var runs atomic.Int32
	client := &stubChatClient{streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
		stubMessageStream(core.Message{
			Role: core.RoleAssistant,
			ToolCalls: []core.ToolCall{
				{ID: "call_1", Type: "function", Function: core.Function{Name: "count", Arguments: `{}`}},
			},
		}),
		stubMessageStream(core.Message{Role: core.RoleAssistant, Content: "done"}),
	}}
	engine := newLoopEngine(t, core.ModelConfig{Name: "stub"}, sess, client, countingTool(&runs))

	var order []string
	for ev, loopErr := range engine.Loop(t.Context(), "run it", LoopOpts{}) {
		require.NoError(t, loopErr)
		switch e := ev.(type) {
		case session.RequestStarted:
			order = append(order, "request")
		case session.AssistantMessageUpdate:
			order = append(order, "assistant")
		case session.ToolData:
			if e.Run.Status == session.ToolDone {
				order = append(order, "tool-done")
			}
		}
	}

	require.Equal(t, []string{
		"request", "assistant", "tool-done",
		"request", "assistant",
	}, order, "each request announces itself before its first assistant event")
}

func TestLoopCanceledBeforeStartDoesNotAppendOrCallback(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	client := &stubChatClient{streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
		stubMessageStream(core.Message{Role: core.RoleAssistant, Content: "unreachable"}),
	}}
	engine := newLoopEngine(t, core.ModelConfig{Name: "stub"}, sess, client)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	called := false
	require.NoError(t, runLoop(t, engine, ctx, "do not start", LoopOpts{
		OnPromptAppended: func() { called = true },
	}))
	require.False(t, called)
	require.Empty(t, sess.BuildContext())
	require.Empty(t, client.calls)
}

func TestLoopStopsAfterConsumerCancelsDuringPartialStreamError(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := &stubChatClient{streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
		func(_ context.Context, _ []core.Message) iter.Seq2[core.StreamEvent, error] {
			return func(yield func(core.StreamEvent, error) bool) {
				if !yield(core.StreamEvent{
					Type:  core.StreamEventTypeDelta,
					Delta: core.StreamDelta{ReasoningContent: "thinking"},
				}, nil) {
					return
				}
				cancel()
				yield(core.StreamEvent{}, errors.New("provider stopped"))
			}
		},
	}}
	engine := newLoopEngine(t, core.ModelConfig{Name: "stub"}, sess, client)

	var events int
	engine.Loop(ctx, "stop this", LoopOpts{})(func(event session.Event, err error) bool {
		events++
		assert.NoError(t, err)
		if ctx.Err() != nil {
			update, ok := event.(session.AssistantMessageUpdate)
			assert.True(t, ok)
			assert.Equal(t, session.StateError, update.Message.State)
			return false
		}
		return true
	})
	// 3: the request-start announcement, the delta update, and the error
	// message the consumer rejects — nothing may follow it.
	require.Equal(t, 3, events, "consumer must not be called again after returning false")
}

// fakeCompactClient drives runCompact without a server; Stream is unused.
type fakeCompactClient struct {
	compact func(ctx context.Context) error
}

func (fakeCompactClient) Stream(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error] {
	return func(yield func(core.StreamEvent, error) bool) {
		yield(core.StreamEvent{}, errors.New("fakeCompactClient: Stream is not used here"))
	}
}

func (c fakeCompactClient) Compact(ctx context.Context, _ llm.CompactRequest) (llm.CompactResult, error) {
	return llm.CompactResult{Text: "summary"}, c.compact(ctx)
}

// runCompactWith force-compacts a seeded session whose summary call runs
// during, and reports whether a Failed event was emitted.
func runCompactWith(
	t *testing.T, ctx context.Context, during func(sess *Session),
) (sess *Session, did, failed bool, complete session.CompactionComplete, err error) {
	t.Helper()
	sess, err = NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed},
		core.Message{Role: core.RoleUser, Content: compactionSeed},
	))
	client := fakeCompactClient{compact: func(context.Context) error {
		during(sess)
		return nil
	}}
	engine := newLoopEngine(t, core.ModelConfig{Name: "fake", ContextWindow: 200_000}, sess, client)
	did, err = engine.compactNow(ctx, func(ev session.Event, _ error) bool {
		if c, ok := ev.(session.CompactionComplete); ok {
			complete = c
			failed = c.Failed
		}
		return true
	}, CompactAuto)
	return sess, did, failed, complete, err
}

func requireNoCompactionEntry(t *testing.T, sess *Session) {
	t.Helper()
	for _, entry := range sess.PathEntries() {
		require.NotEqual(t, session.EntryCompaction, entry.GetType(), "no checkpoint was persisted")
	}
}

func TestRunCompactDropsSummaryAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	sess, did, failed, _, err := runCompactWith(t, ctx, func(*Session) { cancel() })
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, did)
	require.True(t, failed)
	requireNoCompactionEntry(t, sess)
}

func TestRunCompactDropsSummaryWhenSessionAdvanced(t *testing.T) {
	sess, did, failed, _, err := runCompactWith(t, t.Context(), func(sess *Session) {
		require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "raced"}))
	})
	require.ErrorContains(t, err, "session advanced")
	require.False(t, did)
	require.True(t, failed)
	requireNoCompactionEntry(t, sess)
}

// The marker event carries the summary text and the entry ID the session will
// replay: the transcript expands the summary, and a caller-invented ID would
// lose that expanded state on resume.
func TestRunCompactReportsSummaryAndEntryID(t *testing.T) {
	sess, did, failed, complete, err := runCompactWith(t, t.Context(), func(*Session) {})
	require.NoError(t, err)
	require.True(t, did)
	require.False(t, failed)
	require.Contains(t, complete.Summary, "summary", "the marker carries the generated text")

	entries := sess.PathEntries()
	require.NotEmpty(t, entries)
	require.Equal(t, session.EntryCompaction, entries[0].GetType())
	persisted := entries[0].(session.CompactionEntry).Compaction
	require.Equal(t, entries[0].GetID(), complete.ID, "marker must point at the persisted entry")
	require.Equal(t, persisted.Summary, complete.Summary, "marker must show what the model reads")
}

// /compact goes through Compact, which must ignore the window threshold and
// persist the same checkpoint the automatic path would.
func TestCompactIgnoresThreshold(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed},
		core.Message{Role: core.RoleUser, Content: compactionSeed},
	))
	engine, err := NewEngine(
		// A 1M window is far from the threshold: only a forced run compacts here.
		core.ModelConfig{Name: "fake", BaseURL: "http://unused.test", ContextWindow: 1_000_000},
		sess,
		fakeCompactClient{},
		NewExecutor(tooldef.NewRegistry(nil), sess.Cwd(), nil),
	)
	require.NoError(t, err)

	// The footer's busy marker has to reach the UI before the provider call, or
	// a slow summary looks like a hang. Record what the provider saw.
	var started, completed, startedAtProvider bool
	engine.client = fakeCompactClient{compact: func(context.Context) error {
		startedAtProvider = started
		return nil
	}}

	did, err := engine.Compact(t.Context(), func(ev session.Event) bool {
		switch e := ev.(type) {
		case session.CompactionStarted:
			started = true
		case session.CompactionComplete:
			completed = !e.Failed
		}
		return true
	})
	require.NoError(t, err)
	require.True(t, did)
	require.True(t, started, "the UI needs the busy marker before the summary call")
	require.True(t, startedAtProvider, "CompactionStarted must be emitted before the provider request")
	require.True(t, completed)

	entries := sess.PathEntries()
	require.Equal(t, session.EntryCompaction, entries[0].GetType())
}

// Esc during a manual compaction cancels it through the public contract: the
// provider may still answer, but a cancelled run must report did=false, a
// cancellation error, a failed completion, and no checkpoint. Exercising it via
// Compact (not runCompact) pins the notification contract the UI reads.
func TestCompactDropsSummaryAfterCancel(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: compactionSeed},
		core.Message{Role: core.RoleAssistant, Content: compactionSeed},
		core.Message{Role: core.RoleUser, Content: compactionSeed},
	))
	engine, err := NewEngine(
		core.ModelConfig{Name: "fake", BaseURL: "http://unused.test", ContextWindow: 1_000_000},
		sess,
		fakeCompactClient{},
		NewExecutor(tooldef.NewRegistry(nil), sess.Cwd(), nil),
	)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var failed bool
	engine.client = fakeCompactClient{compact: func(context.Context) error {
		// The user hits Esc while the provider is thinking, and it answers
		// anyway: the summary that lands afterwards must not become the leaf.
		cancel()
		return nil
	}}

	did, err := engine.Compact(ctx, func(ev session.Event) bool {
		if done, ok := ev.(session.CompactionComplete); ok {
			failed = done.Failed
		}
		return true
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, did)
	require.True(t, failed, "the marker must clear the busy state")
	requireNoCompactionEntry(t, sess)
}

// Nothing outside the retained tail means no summary: the caller reports
// "nothing to compact" rather than a success that reclaimed nothing.
func TestCompactReportsNothingToCompact(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "hi"}))

	engine, err := NewEngine(
		core.ModelConfig{Name: "fake", BaseURL: "http://unused.test", ContextWindow: 1_000_000},
		sess,
		fakeCompactClient{},
		NewExecutor(tooldef.NewRegistry(nil), sess.Cwd(), nil),
	)
	require.NoError(t, err)
	var compacted bool
	engine.client = fakeCompactClient{compact: func(context.Context) error {
		compacted = true
		return nil
	}}

	did, err := engine.Compact(t.Context(), func(session.Event) bool { return true })
	require.NoError(t, err)
	require.False(t, did)
	require.False(t, compacted, "no summary request when the history already fits")
	requireNoCompactionEntry(t, sess)
}

// An empty session is the state /compact hits on a fresh start; it must
// report nothing to compact instead of panicking in the cut planner.
func TestCompactEmptySessionDoesNotPanic(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	engine, err := NewEngine(
		core.ModelConfig{Name: "fake", BaseURL: "http://unused.test", ContextWindow: 1_000_000},
		sess,
		fakeCompactClient{},
		NewExecutor(tooldef.NewRegistry(nil), sess.Cwd(), nil),
	)
	require.NoError(t, err)
	engine.client = fakeCompactClient{compact: func(context.Context) error { return nil }}

	did, err := engine.Compact(t.Context(), nil)
	require.NoError(t, err)
	require.False(t, did)
	requireNoCompactionEntry(t, sess)
}

func TestLoopNonOverflowErrorDoesNotCompact(t *testing.T) {
	var streamHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		streamHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided"}}`))
	}))
	defer server.Close()

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	cfg := core.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "x"}
	engine := newHTTPLoopEngine(t, cfg, sess)

	var lastErr error
	var sawCompact bool
	for ev, err := range engine.Loop(t.Context(), "go", LoopOpts{}) {
		if err != nil {
			lastErr = err
			break
		}
		if _, ok := ev.(session.CompactionStarted); ok {
			sawCompact = true
		}
	}
	require.Error(t, lastErr)
	require.False(t, llm.IsContextOverflow(lastErr))
	require.False(t, sawCompact)
	require.Equal(t, int32(1), streamHits.Load())
}

// midTurnCompactServer streams a tool call, then a final reply, and serves the
// non-streaming compaction summary. Streaming request bodies are recorded so a
// test can see what the model was sent after the mid-turn compaction.
func midTurnCompactServer(bodies *[]map[string]any, compactHits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			*bodies = append(*bodies, body)
			w.Header().Set("Content-Type", "text/event-stream")
			if len(*bodies) == 1 {
				_, _ = fmt.Fprint(w, sseToolCallChunk("call_1", "count", `{}`))
			} else {
				_, _ = fmt.Fprint(w, sseTextChunk("done"))
			}
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		compactHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"role": "assistant", "content": "prior work summarized"},
			}},
		})
	}))
}

// sentContent concatenates the message contents of one request body.
func sentContent(body map[string]any) string {
	var b strings.Builder
	messages, _ := body["messages"].([]any)
	for _, raw := range messages {
		message, _ := raw.(map[string]any)
		content, _ := message["content"].(string)
		b.WriteString(content)
	}
	return b.String()
}

// bulkyTool answers with a result big enough to push the estimated context past
// the threshold on its own.
func bulkyTool() tooldef.Tool {
	return tooldef.Tool{
		Definition: core.ToolDefinition{
			Name:        "count",
			Description: "answer with a large payload",
			Params:      &core.FunctionParameters{Type: "object"},
		},
		Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
			return tooldef.Result{Content: strings.Repeat("y", 12000)}, nil
		},
	}
}

// A turn that keeps calling tools can cross the window while it runs, which the
// turn-end check never sees. The threshold is checked before every request, so
// the summarized prefix is gone from the next one.
func TestLoopCompactsMidTurnBeforeNextRequest(t *testing.T) {
	var bodies []map[string]any
	var compactHits atomic.Int32
	server := midTurnCompactServer(&bodies, &compactHits)
	defer server.Close()

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	// Four seeded turns of ~12k estimated tokens each. The reported usage of the
	// last one (22k) sits below the threshold of a 40k window (23616), so nothing
	// compacts until the tool result lands on top of it.
	require.NoError(t, sess.Append(
		core.Message{Role: core.RoleUser, Content: strings.Repeat("a", 48000), Usage: core.Usage{TotalTokens: 6000}},
		core.Message{
			Role:    core.RoleAssistant,
			Content: strings.Repeat("b", 48000),
			Usage:   core.Usage{TotalTokens: 12000},
		},
		core.Message{Role: core.RoleUser, Content: strings.Repeat("c", 48000), Usage: core.Usage{TotalTokens: 18000}},
		core.Message{
			Role:    core.RoleAssistant,
			Content: strings.Repeat("d", 48000),
			Usage:   core.Usage{TotalTokens: 22000},
		},
	))

	cfg := core.ModelConfig{Name: "fake", BaseURL: server.URL, APIKey: "x", ContextWindow: 40_000}
	engine := newHTTPLoopEngine(t, cfg, sess, bulkyTool())

	var lastErr error
	var sawCompact bool
	for ev, err := range engine.Loop(t.Context(), "continue", LoopOpts{}) {
		if err != nil {
			lastErr = err
			break
		}
		if _, ok := ev.(session.CompactionStarted); ok {
			sawCompact = true
		}
	}

	require.NoError(t, lastErr)
	require.True(t, sawCompact, "the second request should have been preceded by a compaction")
	require.Len(t, bodies, 2)
	require.Equal(t, int32(1), compactHits.Load(),
		"the follow-up attempt has nothing left to cut, so it must not summarize again")

	first := sentContent(bodies[0])
	require.Contains(t, first, strings.Repeat("a", 32))
	require.Contains(t, first, strings.Repeat("b", 32))

	second := sentContent(bodies[1])
	require.NotContains(t, second, strings.Repeat("a", 32), "the summarized prefix must be gone")
	require.NotContains(t, second, strings.Repeat("b", 32))
	require.Contains(t, second, strings.Repeat("c", 32))
	require.Contains(t, second, strings.Repeat("d", 32))
}

// When a model declares an InputLimit tighter than ContextWindow (e.g. OpenAI
// GPT's 922K input cap on a 1.05M total window), proactive compaction triggers
// against InputLimit while summary generation still budgets output against the
// full ContextWindow.
func TestLoopCompactsAtInputLimitKeepingTotalContextWindow(t *testing.T) {
	tests := []struct {
		name        string
		usage       int
		wantCompact bool
	}{
		{name: "below input limit threshold skips compaction", usage: 30_000, wantCompact: false},
		{name: "above input limit threshold compacts proactively", usage: 40_000, wantCompact: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var compactHits, streamHits atomic.Int32
			var compactMaxTokens float64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if stream, _ := body["stream"].(bool); stream {
					streamHits.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = fmt.Fprint(w, sseTextChunk("done"))
					_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
					return
				}
				compactHits.Add(1)
				compactMaxTokens, _ = body["max_tokens"].(float64)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"message":       map[string]any{"role": "assistant", "content": "summarized"},
						"finish_reason": "stop",
					}},
				})
			}))
			defer server.Close()

			sess, err := NewSession(WithCwd(t.TempDir()))
			require.NoError(t, err)
			require.NoError(t, sess.Append(
				core.Message{Role: core.RoleUser, Content: compactionSeed},
				core.Message{Role: core.RoleAssistant, Content: compactionSeed},
				core.Message{Role: core.RoleUser, Content: compactionSeed},
				core.Message{
					Role:    core.RoleAssistant,
					Content: compactionSeed,
					Usage:   core.Usage{TotalTokens: tt.usage},
				},
			))

			// InputLimit 50k => threshold 33,616; ContextWindow 1.05M => 128k output cap unclamped.
			cfg := core.ModelConfig{
				Name:          "fake",
				BaseURL:       server.URL,
				APIKey:        "x",
				ContextWindow: 1_050_000,
				InputLimit:    50_000,
				MaxTokens:     128_000,
			}
			engine := newHTTPLoopEngine(t, cfg, sess)

			var sawCompact bool
			for ev, err := range engine.Loop(t.Context(), "continue", LoopOpts{}) {
				require.NoError(t, err)
				if _, ok := ev.(session.CompactionStarted); ok {
					sawCompact = true
				}
			}

			assert.Equal(t, tt.wantCompact, sawCompact)
			assert.Equal(t, int32(1), streamHits.Load())
			if tt.wantCompact {
				assert.Equal(t, int32(1), compactHits.Load())
				assert.InDelta(t, 128_000, compactMaxTokens, 0.5,
					"summary output budget must still use total ContextWindow, not InputLimit")
			} else {
				assert.Zero(t, compactHits.Load())
			}
		})
	}
}

func TestLoopStopsDuringCompaction(t *testing.T) {
	for _, stopAtStart := range []bool{true, false} {
		name := "failed completion"
		if stopAtStart {
			name = "start"
		}
		t.Run(name, func(t *testing.T) {
			sess, err := NewSession(WithCwd(t.TempDir()))
			require.NoError(t, err)
			require.NoError(t, sess.Append(
				core.Message{Role: core.RoleUser, Content: compactionSeed},
				core.Message{Role: core.RoleAssistant, Content: compactionSeed},
				core.Message{Role: core.RoleUser, Content: compactionSeed},
			))
			var compacts int
			client := fakeCompactClient{compact: func(context.Context) error {
				compacts++
				return errors.New("summary failed")
			}}
			engine, err := NewEngine(core.ModelConfig{Name: "stub", ContextWindow: 40_000}, sess, client,
				NewExecutor(tooldef.NewRegistry(nil), sess.Cwd(), nil))
			require.NoError(t, err)
			var events int
			for event, err := range engine.Loop(t.Context(), "go", LoopOpts{}) {
				require.NoError(t, err)
				events++
				if stopAtStart {
					require.IsType(t, session.CompactionStarted{}, event)
					break
				}
				if complete, ok := event.(session.CompactionComplete); ok {
					require.True(t, complete.Failed)
					break
				}
			}
			if stopAtStart {
				require.Equal(t, 1, events)
				require.Zero(t, compacts)
			} else {
				require.Equal(t, 2, events)
				require.Equal(t, 1, compacts)
			}
			requireNoCompactionEntry(t, sess)
		})
	}
}

func TestLoopStopsToolBatchWithoutRunningTools(t *testing.T) {
	for _, readable := range []bool{false, true} {
		name := "sequential"
		if readable {
			name = "concurrent"
		}
		t.Run(name, func(t *testing.T) {
			sess, err := NewSession(WithCwd(t.TempDir()))
			require.NoError(t, err)
			var runs atomic.Int32
			tool := countingTool(&runs)
			tool.Definition.Readable = readable
			client := &stubChatClient{
				streams: []func(context.Context, []core.Message) iter.Seq2[core.StreamEvent, error]{
					stubMessageStream(core.Message{Role: core.RoleAssistant, ToolCalls: []core.ToolCall{
						{ID: "first", Type: "function", Function: core.Function{Name: "count", Arguments: `{}`}},
						{ID: "second", Type: "function", Function: core.Function{Name: "count", Arguments: `{}`}},
					}}),
				},
			}
			engine, err := NewEngine(core.ModelConfig{Name: "stub"}, sess, client,
				NewExecutor(tooldef.NewRegistry([]tooldef.Tool{tool}), sess.Cwd(), nil))
			require.NoError(t, err)
			var toolEvents int
			for event, err := range engine.Loop(t.Context(), "go", LoopOpts{}) {
				require.NoError(t, err)
				if _, ok := event.(session.ToolData); ok {
					toolEvents++
					break
				}
			}
			require.Equal(t, 1, toolEvents)
			require.Zero(t, runs.Load())
			require.Len(t, client.calls, 1)
			require.NoError(t, t.Context().Err(), "stopping a consumer must not cancel its parent")
		})
	}
}

func TestNewEngineRegistersJobs(t *testing.T) {
	mgr, err := job.New(t.TempDir(), jobtest.Completed("ok", nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	eng, err := (Runtime{Jobs: mgr}).NewEngine(
		core.ModelConfig{Name: "fake", BaseURL: "http://127.0.0.1:9", APIKey: "x"},
		sess,
		nil,
		nil,
	)
	require.NoError(t, err)
	assert.Contains(t, eng.executor.registry, "agent_spawn")
}

// Extensions reach a parent engine through RegisterTool; sub-agents take
// CoreTools, so the same tools never leak into a child.
func TestRuntimeToolsAddExtensionTools(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	r := loadExt(t, extcore.HostConfig{
		Host:      ext.HostOpts{SessionID: sess.ID(), Cwd: sess.Cwd()},
		BaseTools: (Runtime{}).CoreTools(sess, nil),
	}, `package main
import (
  "context"
  "encoding/json"
  "github.com/pulseaiclub/phi/ext/go"
  "github.com/pulseaiclub/phi/ext/go/phi"
)
func main() {
  m := phi.New("greet", "0.0.1")
  m.RegisterTool(ext.Tool{
    Name:        "greet",
    Description: "Greet someone",
    TimeoutSec:  120,
    Parameters:  map[string]any{"type": "object"},
    Execute: func(context.Context, json.RawMessage) (ext.ToolResult, error) {
      return ext.ToolResult{Content: "hi"}, nil
    },
  })
  _ = m.Run()
}
`)
	coreTools := (Runtime{}).CoreTools(sess, nil)
	for _, tool := range coreTools {
		assert.NotEqual(t, "greet", tool.Definition.Name)
	}

	eng, err := (Runtime{}).NewEngine(testModel, sess, r, nil)
	require.NoError(t, err)
	assert.Contains(t, eng.executor.registry, "greet")

	// A child runs the role list verbatim: no extension tools, no agent_*.
	child, err := (Runtime{}).NewEngineWithTools(testModel, sess, r, mustExploreSpec(t).Tools)
	require.NoError(t, err)
	assert.NotContains(t, child.executor.registry, "greet")
}

func TestRuntimeExactToolsSystemPrompt(t *testing.T) {
	requests := make(chan openai.Request, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openai.Request
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		requests <- req
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, sseTextChunk("ok"), "data: [DONE]\n\n")
	}))
	defer server.Close()
	cfg := testModel
	cfg.BaseURL = server.URL
	cwd := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(cwd, "AGENTS.md"), []byte("project instructions"), 0o600))
	rt := Runtime{}
	for _, system := range []string{"", "custom prompt"} {
		sess, err := NewSession(WithCwd(cwd))
		require.NoError(t, err)
		var eng *Engine
		if system == "" {
			eng, err = rt.NewEngineWithTools(cfg, sess, nil, nil)
		} else {
			eng, err = rt.NewEngineWithToolsAndPrompt(cfg, sess, nil, nil, system)
		}
		require.NoError(t, err)
		for _, err := range eng.Loop(t.Context(), "hello", LoopOpts{}) {
			require.NoError(t, err)
		}
		req := <-requests
		assert.Empty(t, req.Tools)
		require.Len(t, req.Messages, 2)
		assert.Equal(t, core.RoleSystem, req.Messages[0].Role)
		if system == "" {
			assert.Contains(t, req.Messages[0].Content, "project instructions")
		} else {
			assert.Equal(t, system, req.Messages[0].Content)
		}
	}
}

func TestCoreToolsDoesNotMutateBuiltins(t *testing.T) {
	mgr, err := job.New(t.TempDir(), jobtest.Completed("ok", nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	builtin := mustExploreSpec(t).Tools
	rt := Runtime{Jobs: mgr}
	got := rt.CoreTools(sess, builtin)
	assert.Len(t, builtin, len(mustExploreSpec(t).Tools))
	assert.Greater(t, len(got), len(builtin))
}

// mustExploreSpec resolves the explore spec in tests; built-ins always
// resolve. Shared with executor_test.go.
func mustExploreSpec(t *testing.T) ChildSpec {
	t.Helper()
	spec, err := SpecForRole(job.RoleExplore, nil, nil)
	require.NoError(t, err)
	return spec
}

func TestChildToolsHaveNoAgent(t *testing.T) {
	for _, tool := range mustExploreSpec(t).Tools {
		assert.NotContains(t, tool.Definition.Name, "agent_")
	}
}

func TestChildToolsAreReadonly(t *testing.T) {
	names := map[string]bool{}
	for _, tool := range mustExploreSpec(t).Tools {
		names[tool.Definition.Name] = true
	}
	assert.True(t, names["read"])
	assert.True(t, names["grep"])
	assert.True(t, names["bash"])
	assert.False(t, names["write"])
	assert.False(t, names["edit"])
}

var testModel = core.ModelConfig{Name: "test", APIKey: "x", BaseURL: "http://127.0.0.1:9"}

// MCP adds no tools: ls/read/write resolve mcp:// URLs through the executor's
// pool, so the registry stays identical with and without a pool.
func TestEngineMCPAddsNoTools(t *testing.T) {
	pool := mcp.NewPool(map[string]mcp.ServerConfig{
		"echo": {Command: []string{"true"}},
	})

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	eng, err := (Runtime{MCP: pool}).NewEngine(testModel, sess, nil, nil)
	require.NoError(t, err)
	for _, name := range []string{"ls", "read", "write", "bash"} {
		assert.Contains(t, eng.executor.registry, name, "missing tool %s", name)
	}
	for _, name := range []string{"mcp_list", "mcp_inspect", "mcp_call"} {
		assert.NotContains(t, eng.executor.registry, name, "meta tool %s should no longer exist", name)
	}

	sess2, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	eng2, err := (Runtime{}).NewEngineWithTools(testModel, sess2, nil, mustExploreSpec(t).Tools)
	require.NoError(t, err)
	assert.NotContains(t, eng2.executor.registry, "mcp_list")
}
