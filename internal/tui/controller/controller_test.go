package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/llm/openai"
	"github.com/pulseaiclub/phi/internal/project"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/specmode"

	"github.com/pulseaiclub/phi/internal/extension"

	"github.com/pulseaiclub/phi/internal/job"
)

func TestNewController_ReadyEngine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "test-model")
	t.Setenv("PHI_API_KEY", "test-key")
	t.Setenv("PHI_BASE_URL", "http://127.0.0.1:9")

	cwd := t.TempDir()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	require.NoError(t, proj.LoadConfig())

	bus := NewBus(nil)
	ctrl, err := NewController(bus, proj)
	require.NoError(t, err)
	t.Cleanup(ctrl.Close)
	require.NotNil(t, ctrl)
	require.NotNil(t, ctrl.engine)
	assert.Equal(t, cwd, ctrl.sess.Cwd())
	assert.NotEmpty(t, ctrl.SessionDir())
	assert.Same(t, proj, ctrl.proj)
}

func TestModelLifecycle(t *testing.T) {
	ctrl := newTestController(t, "http://127.0.0.1:9")
	cwd := ctrl.proj.Root()
	flush := func() {
		require.NoError(t, ctrl.sess.Append(core.Message{Role: core.RoleUser, Content: "hello"}))
		require.NoError(t, ctrl.sess.Append(core.Message{Role: core.RoleAssistant, Content: "done"}))
	}

	require.NoError(t, ctrl.SetModel("primary"))
	firstID := ctrl.SessionID()
	flush()
	require.NoError(t, ctrl.NewSession())
	secondID := ctrl.SessionID()
	require.NoError(t, ctrl.SetModel("secondary"))
	flush()

	_, err := ctrl.Resume(firstID)
	require.NoError(t, err)
	assert.Equal(t, "primary", ctrl.ModelName())
	_, err = ctrl.Resume(secondID)
	require.NoError(t, err)
	assert.Equal(t, "secondary", ctrl.ModelName())
	require.NoError(t, ctrl.NewSession())
	assert.Equal(t, "secondary", ctrl.ModelName())

	ctrl.Close()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	restarted, err := NewController(NewBus(nil), proj)
	require.NoError(t, err)
	defer restarted.Close()
	assert.Equal(t, "primary", restarted.ModelName(), "startup must use the configured default")
	_, err = restarted.Resume(secondID)
	require.NoError(t, err)
	assert.Equal(t, "secondary", restarted.ModelName(), "resume must restore only the selected session's model")
}

func TestAgentToolsFollowSettingsAcrossModelSwitch(t *testing.T) {
	ctrl := newTestController(t, "http://127.0.0.1:9")
	id := ctrl.SessionID()
	// The installed engine is built from exactly this runtime, so its CoreTools
	// are the base and agent_* tools that engine actually registers.
	toolNames := func() []string {
		list := ctrl.runtime().CoreTools(ctrl.sess, nil)
		names := make([]string, 0, len(list))
		for _, tool := range list {
			names = append(names, tool.Definition.Name)
		}
		return names
	}
	require.NoError(t, ctrl.SetAgentsEnabled(true))
	require.NoError(t, ctrl.SetModel("secondary"))
	assert.Contains(t, toolNames(), "agent_spawn")
	require.NoError(t, ctrl.SetAgentsEnabled(false))
	assert.NotContains(t, toolNames(), "agent_spawn")
	assert.Contains(t, toolNames(), "bash")
	assert.Equal(t, id, ctrl.SessionID())
}

func newTestController(t *testing.T, baseURL string) *EngineController {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "primary")
	t.Setenv("PHI_API_KEY", "test-key")
	t.Setenv("PHI_BASE_URL", baseURL)
	t.Setenv(loader.EnvExtensions, "off")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".phi"), 0o700))
	config := fmt.Sprintf(`models:
  - name: primary
    api: OpenAI
    api_key: test-key
    base_url: %q
  - name: secondary
    api: OpenAI
    api_key: test-key
    base_url: %q
`, baseURL, baseURL)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".phi", "config.yaml"), []byte(config), 0o600))
	cwd := t.TempDir()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	ctrl, err := NewController(NewBus(nil), proj)
	require.NoError(t, err)
	t.Cleanup(ctrl.Close)
	return ctrl
}

func TestStartSpecDraftPublishesReview(t *testing.T) {
	requests := make(chan openai.Request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openai.Request
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		select {
		case requests <- req:
		default:
			http.Error(w, "unexpected request after submit_spec", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1",`+
			`"type":"function","function":{"name":"submit_spec",`+
			`"arguments":"{\"title\":\"Add Search Filters\",\"plan\":\"# Steps\"}"}}]},`+
			`"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	ctrl := newTestController(t, server.URL)
	require.NoError(t, ctrl.SetAgentsEnabled(true))
	require.NoError(t, ctrl.SetModel("secondary"))
	parent := ctrl.sess
	require.NoError(t, parent.Append(core.Message{Role: core.RoleAssistant, Content: "private context"}))
	before, err := os.ReadFile(parent.File())
	require.NoError(t, err)

	require.NoError(t, ctrl.StartSpecDraft("add filters"))
	assert.NotEqual(t, parent.ID(), ctrl.SessionID())
	assert.Equal(t, ctrl.SessionDir(), filepath.Dir(ctrl.SessionFile()))
	var gen int
	var reviews []SpecReviewMsg
	msg := waitLoopMsg(t, ctrl.bus, func(m Msg) bool {
		switch v := m.(type) {
		case LoopStartedMsg:
			gen = v.Gen
		case SpecReviewMsg:
			reviews = append(reviews, v)
		case LoopFinishedMsg:
			return true
		}
		return false
	}, "spec draft did not finish")
	require.Equal(t, LoopFinishedMsg{Gen: gen}, msg)
	require.True(t, ctrl.CurrentLoop(gen))
	require.Len(t, reviews, 1)
	review := reviews[0]
	assert.Equal(t, gen, review.Gen)
	assert.Equal(t, ctrl.proj.Root(), review.Workspace)
	assert.Equal(t, ctrl.SessionID(), review.DraftSessionID)
	assert.Equal(t, "Add Search Filters", review.SpecTitle)
	assert.Contains(t, review.SpecID, "add-search-filters")
	assert.Equal(t, ".phi/specs/"+review.SpecID+".md", review.RelativePath)
	assert.Equal(t, filepath.Join(review.Workspace, review.RelativePath), review.SpecFilePath)
	plan, err := os.ReadFile(review.SpecFilePath)
	require.NoError(t, err)
	assert.Equal(t, "# Steps\n", string(plan))
	assert.Equal(t, parent.ID(), forkHeader(t, ctrl.SessionFile()).ParentSession)
	after, err := os.ReadFile(parent.File())
	require.NoError(t, err)
	assert.Equal(t, before, after)

	req := <-requests
	assert.Equal(t, "secondary", req.Model)
	require.Len(t, req.Messages, 2)
	assert.Equal(t, specmode.DraftSystemPrompt, req.Messages[0].Content)
	assert.Equal(t, "add filters", req.Messages[1].Content)
	var names []string
	for _, tool := range req.Tools {
		names = append(names, tool.Function.Name)
	}
	assert.ElementsMatch(t, []string{"read", "grep", "find", "ls", "submit_spec"}, names)
}

func TestStartSpecDraftRejectsEmptyTaskAndExtensionModel(t *testing.T) {
	r := loadResolveModelRunner(t)
	ctrl := newTestController(t, "http://127.0.0.1:9")
	ctrl.swapExtensionRunner(r)
	cfg, err := resolveModelConfig(ctrl.proj.Config(), r, "echo")
	require.NoError(t, err)
	eng, err := ctrl.newEngine(cfg, r, ctrl.sess)
	require.NoError(t, err)
	ctrl.installEngine(eng, ctrl.sess, cfg)
	parent := ctrl.sess
	require.ErrorContains(t, ctrl.StartSpecDraft(" \t\n"), "task")
	require.ErrorContains(t, ctrl.StartSpecDraft("add filters"), `extension-served model "echo"`)
	assert.Same(t, parent, ctrl.sess)
	assert.Same(t, eng, ctrl.engine)
	assert.True(t, ctrl.CurrentLoop(0))
}

func TestNewSessionRetainsThinking(t *testing.T) {
	ctrl := newThinkingTestController(t, setupThinkingTest(t, core.OpenAI, "http://127.0.0.1:9"))
	require.NoError(t, ctrl.SetThinkLevel(core.Low))
	require.NoError(t, ctrl.NewSession())
	assert.Equal(t, core.Low, ctrl.ThinkLevel())
}

func TestModelSwitchUsesConfiguredThinking(t *testing.T) {
	requests := make(chan map[string]any, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(
			w,
			"data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		)
	}))
	defer server.Close()
	cwd := setupThinkingTest(t, core.OpenAI, server.URL)
	ctrl := newThinkingTestController(t, cwd)

	for _, tc := range []struct {
		model string
		mode  core.ThinkMode
	}{{"secondary", core.High}, {"primary", core.Off}} {
		require.NoError(t, ctrl.SetThinkLevel(core.Low))
		require.NoError(t, ctrl.SetModel(tc.model))
		assert.Equal(t, tc.mode, ctrl.ThinkLevel())
		for _, err := range ctrl.engine.Loop(t.Context(), "hello", agent.LoopOpts{}) {
			require.NoError(t, err)
		}
		select {
		case body := <-requests:
			assert.Equal(t, tc.model, body["model"])
			if tc.mode == core.Off {
				assert.NotContains(t, body, "reasoning_effort")
			} else {
				assert.Equal(t, string(tc.mode), body["reasoning_effort"])
			}
		default:
			require.FailNow(t, "model switch did not send a request")
		}
	}
}

func TestModelSwitchExplicitHighRequestUnchanged(t *testing.T) {
	for _, tc := range []struct {
		api     core.RouterType
		path    string
		fixture string
	}{
		{
			api:  core.OpenAI,
			path: "/chat/completions",
			fixture: "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\n" +
				"data: [DONE]\n\n",
		},
		{
			api:  core.OpenAIResponses,
			path: "/responses",
			fixture: "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":3," +
				"\"output_tokens\":1,\"total_tokens\":4}}}\n\n",
		},
	} {
		t.Run(string(tc.api), func(t *testing.T) {
			requests := make(chan map[string]any, 4)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tc.path, r.URL.Path)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				requests <- body
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, tc.fixture)
			}))
			defer server.Close()
			cwd := setupThinkingTest(t, tc.api, server.URL)

			run := func(ctrl *EngineController, prompt string) map[string]any {
				t.Helper()
				var text string
				for ev, err := range ctrl.engine.Loop(t.Context(), prompt, agent.LoopOpts{}) {
					require.NoError(t, err)
					if update, ok := ev.(session.AssistantMessageUpdate); ok &&
						update.Message.State == session.StateComplete {
						text = update.Message.FlatText()
					}
				}
				require.Equal(t, "OK", text, "fixture must produce a completed assistant response")
				select {
				case body := <-requests:
					require.Empty(t, requests, "expected exactly one request per turn")
					return body
				default:
					require.FailNow(t, "model switch did not send a request")
					return nil
				}
			}

			var bodies []map[string]any
			var sessionIDs []string
			for _, explicitHigh := range []bool{false, true} {
				ctrl := newThinkingTestController(t, cwd)
				sessionIDs = append(sessionIDs, ctrl.sess.ID())
				// Seed identical history in fresh sessions so the extra setter is the only variable.
				run(ctrl, "remember this exchange")
				require.NoError(t, ctrl.SetThinkLevel(core.Low))
				require.Equal(t, core.Low, ctrl.ThinkLevel())
				require.NoError(t, ctrl.SetModel("secondary"))
				require.Equal(t, core.High, ctrl.ThinkLevel())
				if explicitHigh {
					require.NoError(t, ctrl.SetThinkLevel(core.High))
				}
				body := run(ctrl, "hello")
				require.Equal(t, "secondary", body["model"])
				if tc.api == core.OpenAI {
					require.Equal(t, "high", body["reasoning_effort"])
				} else {
					reasoning, ok := body["reasoning"].(map[string]any)
					require.True(t, ok, "Responses request must contain reasoning")
					require.Equal(t, "high", reasoning["effort"])
				}
				bodies = append(bodies, body)
			}
			require.NotEqual(t, sessionIDs[0], sessionIDs[1], "controllers must use separate fresh sessions")
			// JSON decoding normalizes object order and whitespace; no request fields are excluded.
			assert.Equal(t, bodies[0], bodies[1], "explicit High must not change the complete outgoing request")
		})
	}
}

func setupThinkingTest(t *testing.T, api core.RouterType, baseURL string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, key := range []string{"PHI_MODEL", "PHI_API_KEY", "PHI_BASE_URL", "PHI_THINK_LEVEL"} {
		t.Setenv(key, "")
	}
	t.Setenv(loader.EnvExtensions, "off")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".phi"), 0o700))
	config := fmt.Sprintf(`models:
  - name: primary
    default: true
    api: %s
    api_key: test-key
    base_url: %q
    think_level: off
  - name: secondary
    api: %s
    api_key: test-key
    base_url: %q
    think_level: high
`, api, baseURL, api, baseURL)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".phi", "config.yaml"), []byte(config), 0o600))
	return t.TempDir()
}

func newThinkingTestController(t *testing.T, cwd string) *EngineController {
	t.Helper()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	ctrl, err := NewController(NewBus(nil), proj)
	require.NoError(t, err)
	t.Cleanup(ctrl.Close)
	return ctrl
}

func TestUnsupportedThinkingChangeKeepsSessionConfig(t *testing.T) {
	ctrl := &EngineController{modelCfg: core.ModelConfig{
		Name: "group/auto-glm-5-3-flash", Think: core.ThinkConfig{Enabled: true, Mode: core.Max},
	}}
	require.ErrorContains(t, ctrl.SetThinkLevel(core.Medium), "use low, high, max")
	assert.Equal(t, core.Max, ctrl.ThinkLevel())
	assert.Equal(t, []core.ThinkMode{core.Low, core.High, core.Max}, ctrl.ThinkingModes())
}

func TestFinishLoopClassifiesCancellationAndProviderFailure(t *testing.T) {
	tests := []struct {
		name      string
		ctx       context.Context
		err       error
		wantText  string
		cancelled bool
	}{
		{
			name:      "wrapped cancellation",
			ctx:       t.Context(),
			err:       fmt.Errorf("request stopped: %w", context.Canceled),
			cancelled: true,
		},
		{
			name:      "cancelled context",
			ctx:       cancelledContext(t),
			err:       context.Canceled,
			cancelled: true,
		},
		{
			name:     "provider deadline",
			ctx:      t.Context(),
			err:      fmt.Errorf("provider request: %w", context.DeadlineExceeded),
			wantText: "provider request: context deadline exceeded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bus := NewBus(nil)
			ctrl := &EngineController{bus: bus, streamGen: 7}

			ctrl.finishLoop(tt.ctx, 7, tt.err)

			batch := bus.Drain()
			require.Len(t, batch, 1)
			finished, ok := batch[0].(LoopFinishedMsg)
			require.True(t, ok)
			assert.Equal(t, 7, finished.Gen)
			assert.Equal(t, tt.wantText, finished.ErrorText)
			assert.Equal(t, tt.cancelled, finished.Cancelled)
			assert.Equal(t, tt.wantText != "", retryReady(ctrl))
		})
	}
}

func TestFinishLoopDropsStaleGeneration(t *testing.T) {
	bus := NewBus(nil)
	ctrl := &EngineController{bus: bus, streamGen: 2}

	ctrl.finishLoop(t.Context(), 1, errors.New("stale provider failure"))

	assert.Empty(t, bus.Drain())
	assert.True(t, ctrl.CurrentLoop(2))
	assert.False(t, ctrl.CurrentLoop(1))
}

func TestCancelInvalidatesQueuedLoopResult(t *testing.T) {
	bus := NewBus(nil)
	ctrl := &EngineController{bus: bus, streamGen: 4}

	ctrl.finishLoop(t.Context(), 4, errors.New("provider failure"))
	ctrl.Cancel()

	batch := bus.Drain()
	require.Len(t, batch, 1)
	finished, ok := batch[0].(LoopFinishedMsg)
	require.True(t, ok)
	assert.Equal(t, 4, finished.Gen)
	assert.False(t, ctrl.CurrentLoop(finished.Gen), "Cancel must invalidate a queued completion")
	assert.False(t, retryReady(ctrl))
}

func TestRetryLastPromptResumesWithoutDuplicateUserMessage(t *testing.T) {
	var requests chan struct{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests <- struct{}{}
		http.Error(w, "provider unavailable", http.StatusUnauthorized)
	}))
	defer server.Close()

	ctrl := newThinkingTestController(t, setupThinkingTest(t, core.OpenAI, server.URL))
	_ = ctrl.bus.Drain()
	requests = make(chan struct{}, 4)

	ctrl.StartPrompt("keep this once", nil, nil)
	first := waitLoopFinished(t, ctrl.bus, 1)
	require.NotEmpty(t, first.ErrorText)
	assert.False(t, first.Cancelled)
	assert.True(t, retryReady(ctrl))
	assert.Len(t, userMessages(ctrl), 1)

	require.True(t, ctrl.RetryLastPrompt())
	assert.False(t, retryReady(ctrl), "starting a retry must consume retryReady")
	second := waitLoopFinished(t, ctrl.bus, 2)
	require.NotEmpty(t, second.ErrorText)
	assert.False(t, second.Cancelled)
	assert.Len(t, userMessages(ctrl), 1, "a resumed retry must not append the prompt again")
	assert.True(t, retryReady(ctrl))

	ctrl.Cancel()
	assert.False(t, retryReady(ctrl))
	assert.False(t, ctrl.RetryLastPrompt(), "a cancelled retry must not be retriable")
}

// failedRetryController arms a controller whose first prompt failed on "primary",
// returning the channel of models seen by the mock provider.
func failedRetryController(t *testing.T) (*EngineController, <-chan string) {
	t.Helper()
	models := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		models <- body.Model
		http.Error(w, "provider unavailable", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	ctrl := newThinkingTestController(t, setupThinkingTest(t, core.OpenAI, server.URL))
	_ = ctrl.bus.Drain()
	ctrl.StartPrompt("retry me", nil, nil)
	first := waitLoopFinished(t, ctrl.bus, 1)
	require.NotEmpty(t, first.ErrorText)
	require.Equal(t, "primary", <-models)
	return ctrl, models
}

func TestRetryLastPromptWithModelUsesNewEngineWithoutDuplicateUserMessage(t *testing.T) {
	ctrl, models := failedRetryController(t)

	ok, err := ctrl.RetryLastPromptWithModel("secondary")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "secondary", ctrl.ModelName())

	started := waitLoopStarted(t, ctrl.bus, 1)
	second := waitLoopFinished(t, ctrl.bus, started.Gen)
	require.NotEmpty(t, second.ErrorText)
	require.Equal(t, "secondary", <-models)
	assert.Len(t, userMessages(ctrl), 1, "a resumed retry must not append the prompt again")
}

func TestRetryLastPromptWithModelWithoutFailureDoesNotSwitch(t *testing.T) {
	ctrl := newTestController(t, "http://127.0.0.1:9")
	ok, err := ctrl.RetryLastPromptWithModel("secondary")
	require.NoError(t, err)
	require.False(t, ok)
	assert.Equal(t, "primary", ctrl.ModelName())
}

func TestRetryLastPromptWithModelSameModelSkipsSwitch(t *testing.T) {
	ctrl, models := failedRetryController(t)
	// Break config on disk so any accidental SetModel call fails loudly.
	require.NoError(t, os.WriteFile(ctrl.proj.Global().ConfigFile(), []byte("models: [oops\n"), 0o600))

	ok, err := ctrl.RetryLastPromptWithModel("primary")
	require.NoError(t, err)
	require.True(t, ok)

	started := waitLoopStarted(t, ctrl.bus, 1)
	second := waitLoopFinished(t, ctrl.bus, started.Gen)
	require.NotEmpty(t, second.ErrorText)
	require.Equal(t, "primary", <-models)
	assert.Len(t, userMessages(ctrl), 1)
}

func TestRetryLastPromptWithModelFailedSwitchKeepsEngineAndRetriable(t *testing.T) {
	ctrl, _ := failedRetryController(t)

	// The session writes nothing until it holds an assistant reply. Give it one,
	// then remove the file so the model-change append fails after SetModel has
	// already cancelled the failed loop.
	require.NoError(t, ctrl.sess.Append(core.Message{Role: core.RoleAssistant, Content: "partial"}))
	require.NoError(t, os.Remove(ctrl.SessionFile()))

	ok, err := ctrl.RetryLastPromptWithModel("secondary")
	require.ErrorContains(
		t,
		err,
		"append model change",
		"the failure must come after the cancel, not from config loading",
	)
	require.False(t, ok)
	assert.Equal(t, "primary", ctrl.ModelName(), "a failed switch must keep the previous engine")
	for _, msg := range ctrl.bus.Drain() {
		_, started := msg.(LoopStartedMsg)
		assert.False(t, started, "a failed switch must not start a retry")
	}
	assert.True(t, retryReady(ctrl), "a failed switch must leave the turn retriable")

	require.True(t, ctrl.RetryLastPrompt(), "Retry resumes on the previous engine")
	started := waitLoopStarted(t, ctrl.bus, 2)
	retried := waitLoopFinished(t, ctrl.bus, started.Gen)
	require.NotEmpty(t, retried.ErrorText)
	assert.Equal(t, "primary", ctrl.ModelName())
}

func TestCancelInFlightPromptPublishesSilentCompletion(t *testing.T) {
	requestStarted := make(chan struct{})
	requestCancelled := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(requestStarted) })
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
		close(requestCancelled)
	}))
	defer server.Close()

	ctrl := newThinkingTestController(t, setupThinkingTest(t, core.OpenAI, server.URL))
	_ = ctrl.bus.Drain()
	ctrl.StartPrompt("cancel this", nil, nil)

	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "provider request did not start")
	}

	ctrl.Cancel()
	select {
	case <-requestCancelled:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "provider request was not cancelled")
	}
	assert.False(t, ctrl.CurrentLoop(1), "manual cancellation must invalidate the request generation")
	assert.False(t, retryReady(ctrl))
	assert.False(t, ctrl.RetryLastPrompt(), "a manually cancelled request must not be retriable")
	for _, msg := range ctrl.bus.Drain() {
		finished, ok := msg.(LoopFinishedMsg)
		if ok {
			assert.NotEqual(t, 1, finished.Gen, "cancelled request must not publish a current completion")
		}
	}
}

func cancelledContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

func waitLoopMsg(t *testing.T, bus *Bus, match func(Msg) bool, timeout string) Msg {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-bus.Chan():
			for _, msg := range bus.Drain() {
				if match(msg) {
					return msg
				}
			}
		case <-timer.C:
			require.FailNow(t, "loop message timeout", timeout)
		}
	}
}

func waitLoopStarted(t *testing.T, bus *Bus, afterGen int) LoopStartedMsg {
	t.Helper()
	msg := waitLoopMsg(t, bus, func(m Msg) bool {
		started, ok := m.(LoopStartedMsg)
		return ok && started.Gen > afterGen
	}, fmt.Sprintf("timed out waiting for loop after %d", afterGen))
	return msg.(LoopStartedMsg)
}

func waitLoopFinished(t *testing.T, bus *Bus, gen int) LoopFinishedMsg {
	t.Helper()
	msg := waitLoopMsg(t, bus, func(m Msg) bool {
		finished, ok := m.(LoopFinishedMsg)
		return ok && finished.Gen == gen
	}, fmt.Sprintf("timed out waiting for loop %d completion", gen))
	return msg.(LoopFinishedMsg)
}

func retryReady(ctrl *EngineController) bool {
	ctrl.streamMu.Lock()
	defer ctrl.streamMu.Unlock()
	return ctrl.retryReady
}

func userMessages(ctrl *EngineController) []core.Message {
	var users []core.Message
	for _, entry := range ctrl.sess.PathEntries() {
		message, ok := entry.(session.SessionMessageEntry)
		if ok && message.Message.Role == core.RoleUser {
			users = append(users, message.Message)
		}
	}
	return users
}

func TestSwapExtensionRunner_ClosesPrevious(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "test-model")
	t.Setenv("PHI_API_KEY", "test-key")
	t.Setenv("PHI_BASE_URL", "http://127.0.0.1:9")
	t.Setenv(loader.EnvExtensions, "off")

	cwd := t.TempDir()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	require.NoError(t, proj.LoadConfig())

	ctrl, err := NewController(NewBus(nil), proj)
	require.NoError(t, err)

	first, _, err := extension.Load(t.TempDir(), "")
	require.NoError(t, err)
	require.NotNil(t, first)
	ctrl.bus.Drain() // drop startup messages
	ctrl.swapExtensionRunner(first)
	assert.Same(t, first, ctrl.Extensions())
	assertStatusReset(t, ctrl.bus)

	second, _, err := extension.Load(t.TempDir(), "")
	require.NoError(t, err)
	require.NotNil(t, second)
	ctrl.bus.Drain()
	ctrl.swapExtensionRunner(second)
	assert.Same(t, second, ctrl.Extensions())
	assertStatusReset(t, ctrl.bus)
	// Previous runner must be closed; a second Close is a safe no-op.
	first.Close()

	ctrl.Close()
	assert.Nil(t, ctrl.Extensions())
	// Idempotent.
	ctrl.Close()
}

func TestResumeExtensionLifecycleUsesOutgoingRunner(t *testing.T) {
	t.Setenv("PHI_MODEL", "test-model")
	t.Setenv("PHI_API_KEY", "test-key")
	t.Setenv("PHI_BASE_URL", "http://127.0.0.1:9")

	t.Setenv(loader.EnvExtensions, "")
	t.Setenv("PHI_THINK_LEVEL", "")
	logPath := filepath.Join(t.TempDir(), "lifecycle.log")
	t.Setenv("PHI_TEST_LIFECYCLE_LOG", logPath)
	cwd := t.TempDir()
	extDir := filepath.Join(cwd, ".phi", "extensions", "lifecycle")
	src := `package main

import (
	"fmt"
	"os"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/phi"
)

func record(kind string) {
	f, err := os.OpenFile(os.Getenv("PHI_TEST_LIFECYCLE_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "%s %d\n", kind, os.Getpid())
	_ = f.Close()
}

func main() {
	m := phi.New("lifecycle", "0.0.1")
	m.Subscribe(ext.EventSessionStart, func() { record("start") })
	m.Subscribe(ext.EventSessionShutdown, func() { record("shutdown") })
	_ = m.Run()
}
`
	require.NoError(t, extension.Materialize(t.Context(), extDir, "lifecycle", "0.0.1", src))
	// Build before isolating HOME so Go can use its existing module cache.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	ctrl, err := NewController(NewBus(nil), proj)
	require.NoError(t, err)
	t.Cleanup(ctrl.Close)

	events := func() map[string]map[string]bool {
		data, err := os.ReadFile(logPath)
		if err != nil {
			return nil
		}
		out := make(map[string]map[string]bool)
		for line := range strings.SplitSeq(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			pid := fields[1]
			if _, ok := out[pid]; !ok {
				out[pid] = make(map[string]bool)
			}
			out[pid][fields[0]] = true
		}
		return out
	}
	var oldPID string
	require.Eventually(t, func() bool {
		for pid, got := range events() {
			if got["start"] {
				oldPID = pid
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond)

	outgoing := ctrl.Extensions()
	_, err = ctrl.Resume("missing-session")
	require.Error(t, err)
	assert.Same(t, outgoing, ctrl.Extensions())
	require.Len(t, outgoing.Loaded(), 1)

	target, err := ctrl.sess.Fork()
	require.NoError(t, err)
	_, err = ctrl.Resume(target.ID())
	require.NoError(t, err)

	var incomingPID string
	require.Eventually(t, func() bool {
		got := events()
		for pid, eventSet := range got {
			if pid != oldPID && eventSet["start"] {
				incomingPID = pid
			}
		}
		return incomingPID != "" && got[oldPID]["shutdown"]
	}, 5*time.Second, 10*time.Millisecond)

	got := events()
	assert.True(t, got[oldPID]["shutdown"], "outgoing extension must receive session_shutdown")
	assert.False(t, got[incomingPID]["shutdown"], "incoming extension must not receive outgoing session_shutdown")
}

// assertStatusReset requires a footer extension-status reset message: swapping
// the runner kills the previous subprocesses, whose UI state must not linger.
func assertStatusReset(t *testing.T, bus *Bus) {
	t.Helper()
	for _, m := range bus.Drain() {
		if eff, ok := m.(ExtSessionEffectsMsg); ok && eff.StatusSet && eff.Status == "" {
			return
		}
	}
	require.Fail(t, "expected an extension status reset (ExtSessionEffectsMsg{StatusSet:true, Status:\"\"})")
}

// pathIDs names the entries of the active branch, so a fork can be compared
// with its source without depending on in-memory timestamps.
func pathIDs(s *agent.Session) []string {
	entries := s.PathEntries()
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.GetID())
	}
	return ids
}

// forkTestController seeds one user/assistant round so the session file exists
// and the transcript has something to copy.
func forkTestController(t *testing.T) *EngineController {
	t.Helper()
	ctrl := newThinkingTestController(t, setupThinkingTest(t, core.OpenAI, "http://127.0.0.1:9"))
	require.NoError(t, ctrl.sess.Append(
		core.Message{Role: core.RoleUser, Content: "hello"},
		core.Message{Role: core.RoleAssistant, Content: "hi"},
	))
	return ctrl
}

func TestForkSessionSwitchesToDistinctSessionWithSameContext(t *testing.T) {
	ctrl := forkTestController(t)
	srcID, srcFile := ctrl.SessionID(), ctrl.SessionFile()
	srcPath := pathIDs(ctrl.sess)
	srcBytes, err := os.ReadFile(srcFile)
	require.NoError(t, err)

	newID, err := ctrl.ForkSession()
	require.NoError(t, err)

	assert.NotEqual(t, srcID, newID)
	assert.Equal(t, newID, ctrl.SessionID())
	assert.NotEqual(t, srcFile, ctrl.SessionFile())
	assert.Equal(t, srcPath, pathIDs(ctrl.sess), "the fork starts on the source's branch")
	assert.Equal(t, "primary", ctrl.ModelName(), "the fork keeps the active model")
	assert.NotEmpty(t, ctrl.ReplaySnapshot().Messages, "the transcript survives the fork")

	after, err := os.ReadFile(srcFile)
	require.NoError(t, err)
	assert.Equal(t, srcBytes, after, "forking must not touch the source file")
}

func TestForkSessionPersistsForkAndParent(t *testing.T) {
	ctrl := forkTestController(t)
	srcID := ctrl.SessionID()

	newID, err := ctrl.ForkSession()
	require.NoError(t, err)

	loaded, err := session.OpenSession(ctrl.SessionFile())
	require.NoError(t, err)
	assert.Equal(t, newID, loaded.ID())
	assert.Equal(t, pathIDs(ctrl.sess), pathIDsOf(loaded))
	assert.Equal(t, srcID, forkHeader(t, ctrl.SessionFile()).ParentSession, "the fork records its source")

	list, err := session.ListSessions(ctrl.SessionDir())
	require.NoError(t, err)
	assert.Len(t, ids(list), 2, "both sessions stay available")
	assert.Contains(t, ids(list), srcID)
	assert.Contains(t, ids(list), newID)
}

func TestForkSessionLeavesSourceResumable(t *testing.T) {
	ctrl := forkTestController(t)
	srcID := ctrl.SessionID()
	srcPath := pathIDs(ctrl.sess)

	newID, err := ctrl.ForkSession()
	require.NoError(t, err)
	require.Equal(t, newID, ctrl.SessionID())

	_, err = ctrl.Resume(srcID)
	require.NoError(t, err)
	assert.Equal(t, srcID, ctrl.SessionID())
	assert.Equal(t, srcPath, pathIDs(ctrl.sess))

	_, err = ctrl.Resume(newID)
	require.NoError(t, err)
	assert.Equal(t, srcPath, pathIDs(ctrl.sess), "the fork reopens with the same branch")
}

func TestForkSessionFailureKeepsSourceActive(t *testing.T) {
	ctrl := forkTestController(t)
	srcID := ctrl.SessionID()
	path := pathIDs(ctrl.sess)

	// A file where the session directory belongs makes the fork write fail; it
	// is the only failure this package can force without a fake session store.
	dir := ctrl.SessionDir()
	require.NoError(t, os.RemoveAll(dir))
	require.NoError(t, os.WriteFile(dir, []byte("not a directory"), 0o600))

	id, err := ctrl.ForkSession()
	require.Error(t, err)
	assert.Empty(t, id)
	assert.Equal(t, srcID, ctrl.SessionID(), "a failed fork must not switch sessions")
	assert.Equal(t, path, pathIDs(ctrl.sess), "the source context is untouched")
	assert.NotEmpty(t, ctrl.ReplaySnapshot().Messages)
}

func TestForkSessionOfEmptySession(t *testing.T) {
	ctrl := newThinkingTestController(t, setupThinkingTest(t, core.OpenAI, "http://127.0.0.1:9"))
	require.Empty(t, ctrl.ReplaySnapshot().Messages)

	newID, err := ctrl.ForkSession()
	require.NoError(t, err)
	assert.Equal(t, newID, ctrl.SessionID())
	assert.Empty(t, ctrl.ReplaySnapshot().Messages, "an empty session forks empty")
	assert.Equal(t, ctrl.proj.Root(), ctrl.sess.Cwd())
}

// forkHeader decodes the first line of a session file, which is where a fork
// records the session it came from.
func forkHeader(t *testing.T, path string) session.SessionHeader {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	line, _, _ := bytes.Cut(data, []byte("\n"))
	var header session.SessionHeader
	require.NoError(t, json.Unmarshal(line, &header))
	return header
}

func pathIDsOf(m *session.Manager) []string {
	entries := m.BuildContext()
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.GetID())
	}
	return ids
}

func ids(list []session.SessionMeta) []string {
	out := make([]string, 0, len(list))
	for _, meta := range list {
		out = append(out, meta.ID)
	}
	return out
}

func TestShouldPublishJobProgressDedup(t *testing.T) {
	c := &EngineController{lastJobProgress: make(map[progressSlot]progressSig)}
	p := job.Progress{
		JobID:     "j",
		ToolUseID: "t1",
		Name:      "read",
		Status:    "in-progress",
		Detail:    "a.go",
	}
	require.True(t, c.shouldPublishJobProgress(p), "first should publish")
	require.False(t, c.shouldPublishJobProgress(p), "duplicate should drop")
	p.Status = "done"
	require.True(t, c.shouldPublishJobProgress(p), "status change should publish")
	p2 := job.Progress{
		JobID:     "j",
		ToolUseID: "t2",
		Name:      "bash",
		Status:    "done",
		Detail:    "ls",
	}
	require.True(t, c.shouldPublishJobProgress(p2), "new child should publish")
}

// The tool_use slot and the name+detail fallback slot are distinct rows even
// when their parts spell the same string. A tool_use id with a separator inside
// is not reachable from the model, but it pins key injectivity so a later
// refactor cannot merge the branches back into one joined key.
func TestShouldPublishJobProgressKeyKeepsBranchesApart(t *testing.T) {
	c := &EngineController{lastJobProgress: make(map[progressSlot]progressSig)}
	require.True(t, c.shouldPublishJobProgress(job.Progress{
		JobID: "a", ToolUseID: "n\x00d", Name: "n", Detail: "d", Status: "done",
	}), "tool_use slot should publish")
	require.True(t, c.shouldPublishJobProgress(job.Progress{
		JobID: "a", Name: "n", Detail: "d", Status: "done",
	}), "fallback slot should not dedupe against the tool_use slot")
	require.False(t, c.shouldPublishJobProgress(job.Progress{
		JobID: "a", Name: "n", Detail: "d", Status: "done",
	}), "duplicate fallback slot should still drop")
}

// drainCompactionResults empties the bus and returns compaction results, newest last.
func drainCompactionResults(bus *Bus) []CompactionFinishedMsg {
	var out []CompactionFinishedMsg
	for _, m := range bus.Drain() {
		if result, ok := m.(CompactionFinishedMsg); ok {
			out = append(out, result)
		}
	}
	return out
}

// /compact on a fresh session has nothing to walk. It must report that state
// rather than a success that reclaimed nothing (and must not panic in the cut
// planner, which indexes the first retained entry).
func TestCompactReportsNothingToCompact(t *testing.T) {
	ctrl := newTestController(t, "http://127.0.0.1:1")

	require.NoError(t, ctrl.Compact())

	var got CompactionFinishedMsg
	require.Eventually(t, func() bool {
		results := drainCompactionResults(ctrl.bus)
		if len(results) == 0 {
			return false
		}
		got = results[len(results)-1]
		return true
	}, 5*time.Second, 10*time.Millisecond)

	assert.False(t, got.Compacted)
	assert.NoError(t, got.Err)
}

// The slot is claimed for as long as a summary runs: a second /compact must be
// refused, because both would cut the same leaf and the loser would abort on
// the anchor check. Releasing the slot must accept the next one.
func TestBeginCompactionRefusesConcurrentRun(t *testing.T) {
	ctrl := newTestController(t, "http://127.0.0.1:1")

	_, ok := ctrl.beginCompaction()
	require.True(t, ok, "the first run claims the slot")

	_, ok = ctrl.beginCompaction()
	require.False(t, ok, "a second run must be refused while the first holds the slot")

	ctrl.endCompaction()
	_, ok = ctrl.beginCompaction()
	require.True(t, ok, "releasing the slot accepts the next run")
	ctrl.endCompaction()
}

// Esc during a compaction cancels the context the summary worker runs on, so it
// cannot keep compacting a session the user is about to switch away from.
func TestCancelCancelsRunningCompaction(t *testing.T) {
	ctrl := newTestController(t, "http://127.0.0.1:1")

	ctx, ok := ctrl.beginCompaction()
	require.True(t, ok)
	require.NoError(t, ctx.Err())

	ctrl.Cancel()
	require.ErrorIs(t, ctx.Err(), context.Canceled, "Cancel must reach the compaction context")
	ctrl.endCompaction()
}

func TestContextWindowUsesCompactionWindow(t *testing.T) {
	ctrl := &EngineController{modelCfg: core.ModelConfig{ContextWindow: 1_050_000, InputLimit: 922_000}}
	assert.Equal(t, 922_000, ctrl.ContextWindow())

	ctrl.modelCfg = core.ModelConfig{ContextWindow: 1_048_576}
	assert.Equal(t, 1_048_576, ctrl.ContextWindow())
}

func TestPublishExtNotifyMapsLevelsToToastKinds(t *testing.T) {
	cases := []struct {
		level string
		want  toast.ToastKind
	}{
		{"", toast.ToastSuccess},
		{"info", toast.ToastSuccess},
		{"nonsense", toast.ToastSuccess},
		{"warn", toast.ToastWarning},
		{"Warning", toast.ToastWarning},
		{"error", toast.ToastError},
		{" ERR ", toast.ToastError},
	}
	for _, tc := range cases {
		bus := NewBus(nil)

		publishExtNotify(bus, "message", tc.level)

		batch := bus.Drain()
		require.Len(t, batch, 1, "level %q", tc.level)
		got, ok := batch[0].(ToastMsg)
		require.True(t, ok, "level %q: expected a ToastMsg, got %T", tc.level, batch[0])
		assert.Equal(t, tc.want, got.Kind, "level %q", tc.level)
		assert.Equal(t, "message", got.Message)
	}
}

func TestAskExtSelectAndInputPublishRequestsAndReturnReplies(t *testing.T) {
	bus := NewBus(nil)
	result := make(chan ext.SelectReply, 1)
	go func() {
		result <- askExtSelect(bus, ext.SelectRequest{Title: "Model", Options: []string{"small", "large"}, Default: 1}, time.Second)
	}()
	select {
	case <-bus.wake:
	case <-time.After(time.Second):
		require.FailNow(t, "select request was not published")
	}
	batch := bus.Drain()
	require.Len(t, batch, 1)
	selectMsg, ok := batch[0].(OverlayMsg)
	require.True(t, ok)
	require.Equal(t, OverlayExtSelect, selectMsg.Kind)
	require.Equal(t, []string{"small", "large"}, selectMsg.Options)
	selectMsg.SelectReply <- ext.SelectReply{Index: 1, Value: "large", OK: true}
	require.Equal(t, ext.SelectReply{Index: 1, Value: "large", OK: true}, <-result)

	bus = NewBus(nil)
	inputResult := make(chan ext.InputReply, 1)
	go func() {
		inputResult <- askExtInput(bus, ext.InputRequest{Title: "Token", Default: "seed", Password: true}, time.Second)
	}()
	select {
	case <-bus.wake:
	case <-time.After(time.Second):
		require.FailNow(t, "input request was not published")
	}
	batch = bus.Drain()
	require.Len(t, batch, 1)
	inputMsg, ok := batch[0].(OverlayMsg)
	require.True(t, ok)
	require.Equal(t, OverlayExtInput, inputMsg.Kind)
	require.Equal(t, "seed", inputMsg.Value)
	require.True(t, inputMsg.Password)
	inputMsg.InputReply <- ext.InputReply{Value: "secret", OK: true}
	require.Equal(t, ext.InputReply{Value: "secret", OK: true}, <-inputResult)
}
