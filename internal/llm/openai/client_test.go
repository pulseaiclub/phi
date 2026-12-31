package openai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
)

func TestBuildRequestImages(t *testing.T) {
	cfg := core.ModelConfig{Name: "gpt-4o", APIKey: "k", BaseURL: "https://api.openai.com/v1"}
	req := BuildRequest(cfg, "sys", []core.Message{
		{
			Role:    core.RoleUser,
			Content: "what is this?",
			Images: []core.Image{
				{Data: "QUJD", MimeType: "image/png"},
			},
		},
	}, nil)

	require.Len(t, req.Messages, 2) // system + user
	parts, ok := req.Messages[1].Content.([]any)
	require.True(t, ok, "expected content parts array with images, got %T", req.Messages[1].Content)
	require.Len(t, parts, 2)

	text := parts[0].(map[string]string)
	assert.Equal(t, "text", text["type"])
	assert.Equal(t, "what is this?", text["text"])

	img := parts[1].(map[string]any)
	assert.Equal(t, "image_url", img["type"])
	imageURL := img["image_url"].(map[string]string)
	assert.Equal(t, "data:image/png;base64,QUJD", imageURL["url"])

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"image_url"`)
	assert.NotContains(t, string(body), `"images"`)
}

func TestBuildRequestNilToolParameters(t *testing.T) {
	req := BuildRequest(core.ModelConfig{Name: "gpt-4o"}, "", nil, []core.ToolDefinition{{Name: "read"}})
	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"parameters":null`)
	assert.Contains(t, string(body), `"description":""`, "definition fields stay present when empty")
}

func TestBuildRequestNoImagesKeepsStringContent(t *testing.T) {
	cfg := core.ModelConfig{Name: "gpt-4o", APIKey: "k", BaseURL: "https://api.openai.com/v1"}
	req := BuildRequest(cfg, "", []core.Message{{Role: core.RoleUser, Content: "hi"}}, nil)

	body, err := json.Marshal(req)
	require.NoError(t, err)
	// content must stay a JSON string, not an array, when there are no images.
	var raw struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &raw))
	require.Len(t, raw.Messages, 1)
	assert.Equal(t, `"hi"`, string(raw.Messages[0].Content))
}

// prompt_tokens is the whole prompt, so the parser splits cache reads and
// writes out of it. Vendors disagree on which field carries the hits.
func TestNormalizeUsageSplitsCacheBuckets(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		wire usageWire
		want core.Usage
	}{
		"openai details": {
			wire: usageWire{
				PromptTokens: 10, CompletionTokens: 5,
				PromptTokensDetails: &usageWireDetails{CachedTokens: 4},
			},
			// 10 - 4 cached, plus the 5-token reply.
			want: core.Usage{
				PromptTokens: 6, CompletionTokens: 5, TotalTokens: 15,
				PromptTokensDetails: &core.PromptTokensDetails{CachedTokens: 4},
			},
		},
		"deepseek hit field": {
			wire: usageWire{PromptTokens: 100, CompletionTokens: 20, PromptCacheHitTokens: 80},
			want: core.Usage{
				PromptTokens: 20, CompletionTokens: 20, TotalTokens: 120,
				PromptTokensDetails: &core.PromptTokensDetails{CachedTokens: 80},
			},
		},
		"cache write": {
			wire: usageWire{
				PromptTokens: 100, CompletionTokens: 10,
				PromptTokensDetails: &usageWireDetails{CachedTokens: 30, CacheWriteTokens: 20},
			},
			want: core.Usage{
				PromptTokens: 50, CompletionTokens: 10, TotalTokens: 110,
				PromptTokensDetails: &core.PromptTokensDetails{CachedTokens: 30, CacheWriteTokens: 20},
			},
		},
		"hit field and details agree": {
			wire: usageWire{
				PromptTokens: 100, CompletionTokens: 1, PromptCacheHitTokens: 60,
				PromptTokensDetails: &usageWireDetails{CachedTokens: 60},
			},
			want: core.Usage{
				PromptTokens: 40, CompletionTokens: 1, TotalTokens: 101,
				PromptTokensDetails: &core.PromptTokensDetails{CachedTokens: 60},
			},
		},
		"cache larger than prompt clamps at zero": {
			wire: usageWire{
				PromptTokens: 3, CompletionTokens: 1,
				PromptTokensDetails: &usageWireDetails{CachedTokens: 9},
			},
			want: core.Usage{
				PromptTokens: 0, CompletionTokens: 1, TotalTokens: 10,
				PromptTokensDetails: &core.PromptTokensDetails{CachedTokens: 9},
			},
		},
		"no usage": {wire: usageWire{}, want: core.Usage{}},
	}
	for name, tt := range tests {
		assert.Equal(t, tt.want, normalizeUsage(tt.wire), name)
	}
}

func TestBuildRequestDoesNotInferDeepSeekThinking(t *testing.T) {
	cfg := core.ModelConfig{Name: "deepseek-flash", Think: core.ThinkConfig{Enabled: true, Mode: core.High}}
	req := BuildRequest(cfg, "", []core.Message{{Role: core.RoleUser, Content: "hi"}}, nil)
	assert.Nil(t, req.Thinking)
	assert.Equal(t, "high", req.ReasoningEffort)
}

func TestBuildRequestDropsThoughtSignature(t *testing.T) {
	cfg := core.ModelConfig{Name: "gpt-4o", APIKey: "k", BaseURL: "https://api.openai.com/v1"}
	calls := []core.ToolCall{{
		ID: "read", Type: "function", ThoughtSignature: "sig-a",
		Function: core.Function{Name: "read", Arguments: `{"path":"a.go"}`},
	}}
	req := BuildRequest(cfg, "", []core.Message{
		{Role: core.RoleUser, Content: "hi"},
		{Role: core.RoleAssistant, ToolCalls: calls},
	}, nil)

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "thought_signature")
	assert.Contains(t, string(body), `"name":"read"`)
	assert.Equal(t, "sig-a", calls[0].ThoughtSignature, "the session's copy keeps its signature")
}

// Some gateways answer with content parts even for plain text; that must fail
// loudly instead of persisting an empty summary.
func TestCompactRequestRejectsNonStringContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(
			[]byte(`{"choices":[{"message":{"role":"assistant","content":[{"type":"text","text":"summary"}]},` +
				`"finish_reason":"stop"}]}`),
		)
	}))
	defer srv.Close()

	cfg := core.ModelConfig{Name: "gateway-model", BaseURL: srv.URL}
	_, err := CompactRequest(t.Context(), srv.Client(), cfg, NewCompactRequest(cfg, "summarize", 0))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "message content is []interface {}, want string")
}

func TestMessageDomainContent(t *testing.T) {
	withCalls := message{
		Role:    core.RoleAssistant,
		Content: "hi",
		ToolCalls: []apiToolCall{{
			ID: "c1", Type: "function", Function: apiFunction{Name: "read", Arguments: "{}"},
		}},
	}
	got, err := withCalls.domain()
	require.NoError(t, err)
	assert.Equal(t, core.Message{
		Role:    core.RoleAssistant,
		Content: "hi",
		ToolCalls: []core.ToolCall{{
			ID: "c1", Type: "function", Function: core.Function{Name: "read", Arguments: "{}"},
		}},
	}, got)

	// A tool-call-only reply carries content: null, which is an empty string.
	toolOnly := message{Content: nil}
	got, err = toolOnly.domain()
	require.NoError(t, err)
	assert.Empty(t, got.Content)

	parts := message{Content: []any{map[string]any{"type": "text", "text": "summary"}}}
	_, err = parts.domain()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "message content is []interface {}, want string")
}

// streamChunks serves chunks as one SSE reply and collects what the client
// yields for it.
func streamChunks(t *testing.T, chunks ...string) ([]core.StreamEvent, error) {
	t.Helper()
	body := ""
	for _, chunk := range chunks {
		body += "data: " + chunk + "\n\n"
	}
	return streamBody(t, body+"data: [DONE]\n\n")
}

// streamBody is streamChunks for a reply that is not all SSE.
func streamBody(t *testing.T, body string) ([]core.StreamEvent, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	cfg := core.ModelConfig{Name: "gateway-model", BaseURL: srv.URL}
	req := BuildRequest(cfg, "", []core.Message{{Role: core.RoleUser, Content: "hi"}}, nil)
	var events []core.StreamEvent
	var streamErr error
	for ev, err := range StreamChatCompletion(t.Context(), srv.Client(), cfg, req) {
		events = append(events, ev)
		streamErr = err
	}
	return events, streamErr
}

func TestStreamErrorInsideSuccessfulResponse(t *testing.T) {
	const partial = `{"choices":[{"delta":{"role":"assistant","content":"partial"}}]}`
	cases := []struct {
		name  string
		chunk string
		want  string
	}{
		{
			name:  "error object",
			chunk: `{"error":{"message":"Overloaded","type":"server_error"}}`,
			want:  "LLM stream error: Overloaded",
		},
		{
			name: "error next to choices", // the shape OpenRouter documents
			chunk: `{"error":{"code":502,"message":"Provider disconnected unexpectedly"},` +
				`"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}`,
			want: "LLM stream error: Provider disconnected unexpectedly",
		},
		{
			name:  "plain string",
			chunk: `{"error":"model crashed"}`,
			want:  "LLM stream error: model crashed",
		},
		{
			name:  "no message",
			chunk: `{"error":{"code":"overloaded"}}`,
			want:  `LLM stream error: {"error":{"code":"overloaded"}}`,
		},
		{
			name:  "raw tab in the message",
			chunk: "{\"error\":{\"message\":\"out of\tmemory\"}}",
			want:  "LLM stream error: out of memory",
		},
		{
			name:  "another field has the wrong type",
			chunk: `{"choices":"","error":{"message":"Overloaded"}}`,
			want:  "LLM stream error: Overloaded",
		},
		{name: "true", chunk: `{"error":true,"message":"Overloaded"}`, want: "LLM stream error: Overloaded"},
		{name: "number", chunk: `{"error":500,"message":"Overloaded"}`, want: "LLM stream error: Overloaded"},
		{name: "array", chunk: `{"error":["Overloaded"]}`, want: `LLM stream error: {"error":["Overloaded"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events, err := streamChunks(t, partial, tc.chunk)
			require.EqualError(t, err, tc.want)
			require.Len(t, events, 2)
			assert.Equal(t, "partial", events[0].Delta.Content)
			assert.Equal(t, core.StreamEventTypeError, events[1].Type)
			assert.Equal(t, tc.want, events[1].Err)
			assert.Nil(t, events[1].Final, "stream failure must not produce an assistant completion")

			// The error can also be the first and only event.
			events, err = streamChunks(t, tc.chunk)
			require.EqualError(t, err, tc.want)
			require.Len(t, events, 1)
		})
	}
}

// Some gateways put a null "error" on every chunk of a healthy reply.
func TestStreamIgnoresEmptyError(t *testing.T) {
	for _, empty := range []string{`null`, `false`, `0`, `0.0`, `""`, `{}`, `{ }`, `[]`, `[ ]`} {
		t.Run(empty, func(t *testing.T) {
			events, err := streamChunks(t,
				`{"error":`+empty+`,"choices":[{"delta":{"role":"assistant","content":"all "}}]}`,
				`{"error":`+empty+`,"choices":[{"delta":{"content":"good"}}]}`,
			)
			require.NoError(t, err)
			require.Len(t, events, 3)
			require.NotNil(t, events[2].Final)
			assert.Equal(t, "all good", events[2].Final.Content)
		})
	}
}

func TestStreamJSONErrorWithoutData(t *testing.T) {
	const (
		partial    = `data: {"choices":[{"delta":{"content":"partial"}}]}` + "\n\n"
		overloaded = `{"error":{"message":"Overloaded","type":"server_error"}}`
		want       = "LLM stream error: Overloaded"
	)
	events, err := streamBody(t, overloaded)
	require.EqualError(t, err, want)
	require.Len(t, events, 1)

	for _, end := range []string{"", "\n\ndata: [DONE]\n\n"} {
		events, err = streamBody(t, partial+overloaded+end)
		require.EqualError(t, err, want)
		require.Len(t, events, 2)
		assert.Equal(t, "partial", events[0].Delta.Content)
		assert.Equal(t, want, events[1].Err)
		assert.Nil(t, events[1].Final, "stream failure must not produce an assistant completion")
	}

	// An empty error is not a failure in this form either.
	events, err = streamBody(t, `{"error":{}}`+"\n\n"+partial)
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.NotNil(t, events[1].Final)
	assert.Equal(t, "partial", events[1].Final.Content)
}
