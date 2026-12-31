package anthropic

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
)

func TestBuildRequestSystemIsArray(t *testing.T) {
	cfg := core.ModelConfig{Name: "claude-sonnet-4-20250514", APIKey: "k", BaseURL: "https://api.anthropic.com"}
	req := BuildRequest(cfg, "You are helpful.", []core.Message{
		{Role: core.RoleUser, Content: "Hi"},
	}, nil)

	body, err := json.Marshal(req)
	require.NoError(t, err)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &raw))

	systemRaw, ok := raw["system"]
	require.True(t, ok, "expected system field in request body")
	var asBlocks []sysBlock
	err = json.Unmarshal(systemRaw, &asBlocks)
	require.NoError(t, err, "system must be an array, got: %s", string(systemRaw))
	require.Len(t, asBlocks, 1)
	require.Equal(t, "text", asBlocks[0].Type)
	require.Contains(t, asBlocks[0].Text, "helpful")
	require.NotNil(t, asBlocks[0].CacheControl, "expected cache_control on system block")
}

func TestBuildRequestMergesToolResults(t *testing.T) {
	cfg := core.ModelConfig{Name: "claude-sonnet-4-20250514", APIKey: "k", BaseURL: "https://api.anthropic.com"}
	req := BuildRequest(cfg, "", []core.Message{
		{Role: core.RoleUser, Content: "run tools"},
		{
			Role: core.RoleAssistant,
			ToolCalls: []core.ToolCall{
				{ID: "call_01", Function: core.Function{Name: "read", Arguments: `{"path":"a.go"}`}},
				{ID: "call_02", Function: core.Function{Name: "read", Arguments: `{"path":"b.go"}`}},
				{ID: "call_03", Function: core.Function{Name: "read", Arguments: `{"path":"c.go"}`}},
			},
		},
		{Role: core.RoleTool, ToolCallID: "call_01", Content: "a"},
		{Role: core.RoleTool, ToolCallID: "call_02", Content: "b"},
		{Role: core.RoleTool, ToolCallID: "call_03", Content: "c"},
	}, nil)

	require.Len(t, req.Messages, 3)

	results, ok := req.Messages[2].Content.([]anthropicContentBlock)
	require.True(t, ok, "expected tool results as content blocks, got %T", req.Messages[2].Content)
	require.Len(t, results, 3)
	for i, wantID := range []string{"call_01", "call_02", "call_03"} {
		require.Equal(t, "tool_result", results[i].Type, "block %d", i)
		require.Equal(t, wantID, results[i].ToolUseID, "block %d", i)
	}

	body, err := json.Marshal(req)
	require.NoError(t, err)
	sbody := string(body)
	require.Equal(t, 3, strings.Count(sbody, `"tool_result"`))
	require.Equal(t, 2, strings.Count(sbody, `"role":"user"`))
}

func TestBuildRequestUserImages(t *testing.T) {
	cfg := core.ModelConfig{Name: "claude-sonnet-4-20250514", APIKey: "k", BaseURL: "https://api.anthropic.com"}
	req := BuildRequest(cfg, "", []core.Message{
		{
			Role:    core.RoleUser,
			Content: "what is this?",
			Images: []core.Image{
				{Data: "QUJD", MimeType: "image/png"},
				{Data: "REVG", MimeType: "image/jpeg"},
			},
		},
	}, nil)

	require.Len(t, req.Messages, 1)
	blocks, ok := req.Messages[0].Content.([]anthropicContentBlock)
	require.True(t, ok, "expected content blocks, got %T", req.Messages[0].Content)
	require.Len(t, blocks, 3)

	assert.Equal(t, "text", blocks[0].Type)
	assert.Equal(t, "what is this?", blocks[0].Text)
	for i, want := range []struct {
		mediaType string
		data      string
	}{
		{"image/png", "QUJD"},
		{"image/jpeg", "REVG"},
	} {
		b := blocks[i+1]
		assert.Equal(t, "image", b.Type)
		require.NotNil(t, b.Source)
		assert.Equal(t, "base64", b.Source.Type)
		assert.Equal(t, want.mediaType, b.Source.MediaType)
		assert.Equal(t, want.data, b.Source.Data)
	}

	// cache_control must land on the text block, never on an image block.
	assert.NotNil(t, blocks[0].CacheControl, "cache_control must land on the text block")
	for _, b := range blocks[1:] {
		assert.Nil(t, b.CacheControl, "image block must not carry cache_control")
	}

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"media_type"`)
	assert.Contains(t, string(body), `"image/png"`)
	assert.NotContains(t, string(body), `"images"`)
}

func TestBuildRequestToolsSchema(t *testing.T) {
	cfg := core.ModelConfig{Name: "claude-sonnet-4-20250514", APIKey: "k", BaseURL: "https://api.anthropic.com"}
	tools := []core.ToolDefinition{{
		Name:        "read",
		Description: "read a file",
		Params: &core.FunctionParameters{
			Type:       "object",
			Properties: core.Object{"path": core.Object{"type": "string"}},
			Required:   []string{"path"},
		},
	}}

	req := BuildRequest(cfg, "", []core.Message{{Role: core.RoleUser, Content: "hi"}}, tools)
	require.Len(t, req.Tools, 1)
	require.Equal(t, "read", req.Tools[0].Name)
	require.Contains(t, string(req.Tools[0].InputSchema), `"required"`)
	require.NotNil(t, req.Tools[0].CacheControl, "expected cache_control on last tool")
}

func TestProcessStreamTextAndUsage(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"type":"message_start","message":{"usage":{"input_tokens":12,"cache_read_input_tokens":900,"cache_creation_input_tokens":50}}}`,
		"",
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		"",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
		"",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}`,
		"",
		`data: {"type":"message_delta","usage":{"output_tokens":7}}`,
		"",
		`data: {"type":"message_stop"}`,
		"",
	}, "\n")

	events := processForTest(sse)

	var text strings.Builder
	var done *core.StreamEvent
	for _, ev := range events {
		require.NotEqual(t, core.StreamEventTypeError, ev.Type, "stream error: %s", ev.Err)
		switch ev.Type {
		case core.StreamEventTypeDelta:
			text.WriteString(ev.Delta.Content)
		case core.StreamEventTypeDone:
			done = &ev
		}
	}

	require.Equal(t, "Hello world", text.String())
	require.NotNil(t, done, "expected done event")
	msg := done.Final
	require.NotNil(t, msg)
	require.Equal(t, "Hello world", msg.Content)
	// Anthropic input_tokens is already net of cache reads and writes.
	require.Equal(t, 12, msg.Usage.PromptTokens, "PromptTokens")
	require.Equal(t, 7, msg.Usage.CompletionTokens, "CompletionTokens")
	require.Equal(t, 969, msg.Usage.TotalTokens, "TotalTokens")
	require.Equal(t, 900, msg.Usage.CachedTokens())
	require.Equal(t, 50, msg.Usage.CacheWriteTokens())
	require.Equal(t, 969, msg.Usage.ContextTokens(), "all buckets are the context")
}

func TestProcessStreamDeltaUsage(t *testing.T) {
	initial := `{"input_tokens":12,"cache_read_input_tokens":900,"cache_creation_input_tokens":50,"output_tokens":7}`
	for _, tc := range []struct {
		name                           string
		deltas                         []string
		input, cached, written, output int
	}{
		{
			name: "gateway final usage",
			// From the saved DeepSeek Messages tool-result response.
			deltas: []string{`{"input_tokens":75,"cache_read_input_tokens":9216,"cache_creation_input_tokens":0,"output_tokens":2}`},
			input:  75, cached: 9216, output: 2,
		},
		{
			name:   "partial update preserves omitted fields",
			deltas: []string{initial, `{"cache_read_input_tokens":0}`},
			input:  12, written: 50, output: 7,
		},
		{
			name:   "explicit zeros replace earlier counts",
			deltas: []string{initial, `{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":0}`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sse := "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":0,\"cache_read_input_tokens\":0,\"cache_creation_input_tokens\":0,\"output_tokens\":0}}}\n\n"
			for _, delta := range tc.deltas {
				sse += "data: {\"type\":\"message_delta\",\"usage\":" + delta + "}\n\n"
			}
			events := processForTest(sse + "data: {\"type\":\"message_stop\"}\n\n")
			require.NotEmpty(t, events)
			done := events[len(events)-1]
			require.NotNil(t, done.Final)
			u := done.Final.Usage
			assert.Equal(t, tc.input, u.PromptTokens)
			assert.Equal(t, tc.cached, u.CachedTokens())
			assert.Equal(t, tc.written, u.CacheWriteTokens())
			assert.Equal(t, tc.output, u.CompletionTokens)
			assert.Equal(t, tc.input+tc.cached+tc.written+tc.output, u.TotalTokens)
		})
	}
}

func TestProcessStreamMalformedEventDropsNativeState(t *testing.T) {
	// One signed thinking block, optionally with an unparseable payload spliced
	// in. A bad payload is the signal that the captured blocks may not match
	// what the model sent, so the native state must not be replayed.
	thinkingStream := func(bad string) string {
		lines := []string{
			`data: {"type":"message_start","message":{"usage":{"input_tokens":1}}}`,
			"",
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			"",
		}
		if bad != "" {
			lines = append(lines, bad, "")
		}
		return strings.Join(append(lines,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}`,
			"",
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
			"",
			`data: {"type":"content_block_stop","index":0}`,
			"",
			`data: {"type":"message_stop"}`,
			"",
		), "\n")
	}

	t.Run("clean stream keeps the state", func(t *testing.T) {
		events := processForTest(thinkingStream(""))
		done := events[len(events)-1]
		require.Equal(t, core.StreamEventTypeDone, done.Type)
		require.NotNil(t, done.Final)
		require.NotNil(t, done.Final.ProviderState, "a clean thinking turn is replayable")
	})

	t.Run("bad line drops it", func(t *testing.T) {
		events := processForTest(thinkingStream("data: {not json}"))
		done := events[len(events)-1]
		require.Equal(t, core.StreamEventTypeDone, done.Type)
		require.NotNil(t, done.Final)
		assert.Nil(t, done.Final.ProviderState)
	})
}

func TestProcessStreamToolUseAndThinking(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"type":"message_start","message":{"usage":{"input_tokens":5}}}`,
		"",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"let me think"}}`,
		"",
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_01","name":"read"}}`,
		"",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}`,
		"",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"a.go\"}"}}`,
		"",
		`data: {"type":"content_block_stop","index":0}`,
		"",
		`data: {"type":"message_stop"}`,
		"",
	}, "\n")

	events := processForTest(sse)

	var thinking, args string
	var done *core.StreamEvent
	for _, ev := range events {
		require.NotEqual(t, core.StreamEventTypeError, ev.Type, "stream error: %s", ev.Err)
		switch ev.Type {
		case core.StreamEventTypeDelta:
			thinking += ev.Delta.ReasoningContent
			for _, tc := range ev.Delta.ToolCalls {
				args = tc.Function.Arguments
			}
		case core.StreamEventTypeDone:
			done = &ev
		}
	}

	require.Equal(t, "let me think", thinking)
	require.NotNil(t, done, "expected done event")
	msg := done.Final
	require.NotNil(t, msg)
	require.Equal(t, "let me think", msg.ReasoningContent)
	require.Len(t, msg.ToolCalls, 1)
	tc := msg.ToolCalls[0]
	require.Equal(t, "toolu_01", tc.ID)
	require.Equal(t, "read", tc.Function.Name)
	// Fragments are concatenated, not remarshaled. JSONEq would hide whitespace/key-order drift.
	require.Equal(t, `{"path":"a.go"}`, tc.Function.Arguments) //nolint:testifylint // json-eq
	require.Equal(t, `{"path":"a.go"}`, args)                  //nolint:testifylint // json-eq
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "https://api.anthropic.com/v1"},
		{"https://api.anthropic.com", "https://api.anthropic.com/v1"},
		{"https://api.anthropic.com/", "https://api.anthropic.com/v1"},
		{"https://api.anthropic.com/v1", "https://api.anthropic.com/v1"},
		{"http://localhost:8080", "http://localhost:8080/v1"},
	}
	for _, c := range cases {
		require.Equal(t, c.want, normalizeBaseURL(c.in), "normalizeBaseURL(%q)", c.in)
	}
}

func TestStreamErrorInsideSuccessfulResponse(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`,
		`data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
		`data: {"type":"message_stop"}`,
	}, "\n\n") + "\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer server.Close()
	cfg := core.ModelConfig{Name: "claude", BaseURL: server.URL}
	req := BuildRequest(cfg, "", []core.Message{{Role: core.RoleUser, Content: "hi"}}, nil)
	var events []core.StreamEvent
	var streamErr error
	for ev, err := range Stream(t.Context(), server.Client(), cfg, &req) {
		events = append(events, ev)
		streamErr = err
	}
	require.EqualError(t, streamErr, "anthropic stream error: Overloaded")
	require.Len(t, events, 2)
	assert.Equal(t, "partial", events[0].Delta.Content)
	assert.Equal(t, core.StreamEventTypeError, events[1].Type)
	assert.Equal(t, streamErr.Error(), events[1].Err)
	assert.Nil(t, events[1].Final, "stream failure must not produce an assistant completion")
}

func TestProcessStreamErrorShapes(t *testing.T) {
	const partial = `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}` + "\n\n"
	cases := map[string]string{
		"JSON without data:":               `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
		"JSON without data: and type":      `{"error":{"message":"Overloaded"}}`,
		"event without type":               `data: {"error":{"message":"Overloaded"}}`,
		"another field has the wrong type": `data: {"index":"","error":{"message":"Overloaded"}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			events := processForTest(partial + body)
			require.Len(t, events, 2)
			assert.Equal(t, "partial", events[0].Delta.Content)
			assert.Equal(t, core.StreamEventTypeError, events[1].Type)
			assert.Equal(t, "anthropic stream error: Overloaded", events[1].Err)
			assert.Nil(t, events[1].Final, "stream failure must not produce an assistant completion")

			// The error can also be the whole reply.
			whole := processForTest(body)
			require.Len(t, whole, 1)
			assert.Equal(t, "anthropic stream error: Overloaded", whole[0].Err)
		})
	}
}

func TestProcessStreamIgnoresErrorFieldOfOtherEvents(t *testing.T) {
	for _, field := range []string{`null`, `{"type":"","message":""}`} {
		events := processForTest(`data: {"error":` + field + `,"type":"content_block_delta","index":0,` +
			`"delta":{"type":"text_delta","text":"all good"}}`)
		require.Len(t, events, 2)
		require.NotNil(t, events[1].Final)
		assert.Equal(t, "all good", events[1].Final.Content)
	}
}

// processForTest runs processStream and returns the yielded events.
func processForTest(sse string) []core.StreamEvent {
	var events []core.StreamEvent
	processStream(strings.NewReader(sse), func(ev core.StreamEvent, err error) bool {
		if err != nil {
			events = append(events, core.StreamEvent{Type: core.StreamEventTypeError, Err: err.Error()})
			return false
		}
		events = append(events, ev)
		return true
	})
	return events
}

// Thinking tokens draw from max_tokens, and the API requires
// budget_tokens < max_tokens: every enabled level must keep an answer-sized
// allowance beside the budget instead of shrinking the answer away.
func TestBuildRequestThinkingBudget(t *testing.T) {
	cases := []struct {
		name          string
		think         core.ThinkConfig
		wantType      string // "" means no thinking field on the wire
		wantBudget    int    // 0 means no budget_tokens field
		wantMaxTokens int
	}{
		{"disabled", core.ThinkConfig{}, "", 0, defaultMaxTokens},
		{"off", core.ThinkConfig{Enabled: true, Mode: core.Off}, "", 0, defaultMaxTokens},
		{"minimal", core.ThinkConfig{Enabled: true, Mode: core.Minimal}, "enabled", 1024, defaultMaxTokens + 1024},
		{"low", core.ThinkConfig{Enabled: true, Mode: core.Low}, "enabled", 1024, defaultMaxTokens + 1024},
		{"medium", core.ThinkConfig{Enabled: true, Mode: core.Medium}, "enabled", 8192, defaultMaxTokens + 8192},
		{"high", core.ThinkConfig{Enabled: true, Mode: core.High}, "enabled", 16384, defaultMaxTokens + 16384},
		{"xhigh", core.ThinkConfig{Enabled: true, Mode: core.XHigh}, "enabled", 16384, defaultMaxTokens + 16384},
		{"max", core.ThinkConfig{Enabled: true, Mode: core.Max}, "enabled", 16384, defaultMaxTokens + 16384},
		{"empty-is-adaptive", core.ThinkConfig{Enabled: true}, "adaptive", 0, defaultMaxTokens},
		{"unknown-is-adaptive", core.ThinkConfig{Enabled: true, Mode: "bogus"}, "adaptive", 0, defaultMaxTokens},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := core.ModelConfig{Name: "claude-sonnet-4-20250514", Think: tc.think}
			req := BuildRequest(cfg, "", []core.Message{{Role: core.RoleUser, Content: "hi"}}, nil)

			require.Equal(t, tc.wantMaxTokens, req.MaxTokens)
			if tc.wantType == "" {
				require.Nil(t, req.Thinking, "no thinking field expected")
				return
			}
			require.NotNil(t, req.Thinking)
			assert.Equal(t, tc.wantType, req.Thinking.Type)
			if tc.wantBudget == 0 {
				assert.Nil(t, req.Thinking.BudgetTokens)
				return
			}
			require.NotNil(t, req.Thinking.BudgetTokens)
			assert.Equal(t, tc.wantBudget, *req.Thinking.BudgetTokens)
			// What the builder produced must clear the gate Stream will run.
			require.NoError(t, validateThinking(&req))
		})
	}
}

func TestValidateThinking(t *testing.T) {
	require.ErrorContains(t, validateThinking(&AnthropicRequest{
		MaxTokens: defaultMaxTokens,
		Thinking:  &thinkingConfig{Type: "enabled"},
	}), "thinking type enabled requires budget_tokens")
	require.NoError(t, validateThinking(&AnthropicRequest{
		MaxTokens: defaultMaxTokens,
		Thinking:  &thinkingConfig{Type: "disabled"},
	}))
	budget := 8192
	require.ErrorContains(t, validateThinking(&AnthropicRequest{
		MaxTokens: defaultMaxTokens,
		Thinking:  &thinkingConfig{Type: "enabled", BudgetTokens: &budget},
	}), "thinking budget_tokens 8192 must be less than max_tokens 4096")

	tiny := 500
	require.ErrorContains(t, validateThinking(&AnthropicRequest{
		MaxTokens: defaultMaxTokens,
		Thinking:  &thinkingConfig{Type: "enabled", BudgetTokens: &tiny},
	}), "thinking budget_tokens 500 must be at least 1024")

	require.NoError(t, validateThinking(&AnthropicRequest{
		MaxTokens: defaultMaxTokens + budget,
		Thinking:  &thinkingConfig{Type: "enabled", BudgetTokens: &budget},
	}))
	require.NoError(t, validateThinking(&AnthropicRequest{
		MaxTokens: defaultMaxTokens,
		Thinking:  &thinkingConfig{Type: "adaptive"},
	}), "adaptive carries no budget")
	require.NoError(t, validateThinking(&AnthropicRequest{MaxTokens: defaultMaxTokens}))
}

func TestApplyAdaptiveThinking(t *testing.T) {
	for _, tc := range []struct {
		name       string
		compact    bool
		think      core.ThinkConfig
		forced     bool
		allowXHigh bool
		wantType   string
		wantEffort string
	}{
		{"forced_high", false, core.ThinkConfig{Enabled: true, Mode: core.High}, true, true, "adaptive", "high"},
		{"forced_xhigh", false, core.ThinkConfig{Enabled: true, Mode: core.XHigh}, true, true, "adaptive", "xhigh"},
		{"forced_max", false, core.ThinkConfig{Enabled: true, Mode: core.Max}, true, true, "adaptive", "max"},
		{"forced_minimal", false, core.ThinkConfig{Enabled: true, Mode: core.Minimal}, true, true, "adaptive", "low"},
		{"forced_disabled", false, core.ThinkConfig{Enabled: false}, true, true, "adaptive", "low"},
		{"optional_disabled", false, core.ThinkConfig{Enabled: false}, false, false, "disabled", ""},
		{"optional_xhigh_capped", false, core.ThinkConfig{Enabled: true, Mode: core.XHigh}, false, false, "adaptive", "high"},
		{"compact_optional", true, core.ThinkConfig{Enabled: true, Mode: core.High}, false, true, "disabled", ""},
		{"compact_forced", true, core.ThinkConfig{Enabled: true, Mode: core.Max}, true, true, "adaptive", "low"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req *AnthropicRequest
			if tc.compact {
				req = NewCompactRequest("claude-opus-5-5", "summarize", 256)
			} else {
				built := BuildRequest(
					core.ModelConfig{Name: "claude-opus-5-5", Think: tc.think},
					"",
					[]core.Message{{Role: core.RoleUser, Content: "hi"}},
					nil,
				)
				req = &built
			}
			origMaxTokens := req.MaxTokens

			req.ApplyAdaptiveThinking(tc.think, tc.forced, tc.allowXHigh)

			require.NotNil(t, req.Thinking)
			assert.Equal(t, tc.wantType, req.Thinking.Type)
			assert.Nil(t, req.Thinking.BudgetTokens)
			if tc.wantEffort == "" {
				assert.Nil(t, req.OutputConfig)
			} else {
				require.NotNil(t, req.OutputConfig)
				assert.Equal(t, tc.wantEffort, req.OutputConfig.Effort)
			}
			assert.Equal(t, origMaxTokens, req.MaxTokens)
			require.NoError(t, validateThinking(req))
		})
	}
}

// Compaction never sends thinking: its single summarization call must stay a
// plain text request regardless of the session's thinking level.
func TestCompactRequestHasNoThinking(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"summary"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()

	cfg := core.ModelConfig{
		Name: "claude-sonnet-4-20250514", BaseURL: srv.URL, APIKey: "k",
		Think: core.ThinkConfig{Enabled: true, Mode: core.Max},
	}
	_, err := CompactRequest(
		t.Context(),
		http.DefaultClient,
		cfg,
		NewCompactRequest(cfg.Name, "summarize", 100),
	)
	require.NoError(t, err)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &raw))
	_, has := raw["thinking"]
	require.False(t, has, "compact must not send a thinking field")
	var maxTokens int
	require.NoError(t, json.Unmarshal(raw["max_tokens"], &maxTokens))
	require.Equal(t, 100, maxTokens, "compact must preserve the caller's output cap")
}
