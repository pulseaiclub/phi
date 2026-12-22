package extension_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/extension"
	ext "github.com/pulseaiclub/phi/internal/extension/api"
	"github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// localRoot is the workspace's gitignored project extension directory. The
// openai-proxy plugin lives there, so those tests skip in a clean checkout.
var localRoot = filepath.Join("..", "..", ".phi", "extensions")

func loadLocalExtensions(t *testing.T) (*core.Runner, []loader.Warning) {
	t.Helper()
	if _, err := os.Stat(localRoot); os.IsNotExist(err) {
		t.Skipf("no local extensions at %s", localRoot)
	}
	runner, warnings, err := extension.Load(localRoot, "")
	require.NoError(t, err)
	t.Cleanup(runner.Close)
	return runner, warnings
}

var openAIProxyFrames = []string{
	`data: {"choices":[{"delta":{"reasoning_content":"plan"}}]}` + "\n\n",
	`data: {"choices":[{"delta":{"content":"hel"}}]}` + "\n\n",
	`data: {"choices":[{"delta":{"tool_calls":[` +
		`{"index":0,"id":"call_1","type":"function",` +
		`"function":{"name":"bash","arguments":"{\"command\":"}}]}}]}` + "\n\n",
	`data: {"choices":[{"delta":{"tool_calls":[` +
		`{"index":0,"function":{"arguments":"\"ls\"}"}}]}}]}` + "\n\n",
	`data: {"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}` + "\n\n",
	"data: [DONE]\n\n",
}

func TestLoadModelAndStream(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "echo")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: echo\nentry: index.lua\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.lua"), []byte(`
		phi.register_model{name = "direct", base_url = "https://example.test", context_window = 42}
		phi.register_model{
			name = "echo",
			context_window = 1000,
			stream = function(request, emit)
				emit{content = request.messages[1].content, usage = {total_tokens = 2}}
			end,
		}
	`), 0o600))
	runner, warnings, err := extension.Load(root, "")
	require.NoError(t, err)
	require.Empty(t, warnings)
	t.Cleanup(runner.Close)
	require.Len(t, runner.ExtensionModels(), 2)

	route, ok := runner.LookupModel("echo")
	require.True(t, ok)
	assert.Equal(t, "echo", route.Ext)
	messages, _ := json.Marshal([]map[string]string{{"content": "hello"}})
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{Model: "echo", MessagesJSON: messages})
	require.NoError(t, err)
	var events []ext.ModelStreamEvent
	for event, err := range stream {
		require.NoError(t, err)
		events = append(events, event)
	}
	require.Len(t, events, 2)
	assert.Equal(t, "hello", events[0].Content)
	assert.Equal(t, "done", events[1].Type)
}

func TestFailedReloadKeepsPreviousModel(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "echo")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: echo\nentry: index.lua\n"), 0o600))
	entry := filepath.Join(dir, "index.lua")
	require.NoError(t, os.WriteFile(entry, []byte(`
		phi.register_model{
			name = "echo",
			stream = function(request, emit) emit{content = "old"} end,
		}
	`), 0o600))
	runner, warnings, err := extension.Load(root, "")
	require.NoError(t, err)
	require.Empty(t, warnings)
	t.Cleanup(runner.Close)
	require.NoError(t, os.WriteFile(entry, []byte(`phi.register_model{`), 0o600))
	require.Error(t, runner.ReloadExtension("echo"))
	route, ok := runner.LookupModel("echo")
	require.True(t, ok)
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{Model: "echo"})
	require.NoError(t, err)
	for event, err := range stream {
		require.NoError(t, err)
		if event.Content != "" {
			assert.Equal(t, "old", event.Content)
		}
	}
}

func TestLoadRejectsLegacyManifest(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "legacy")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: legacy\nexec: ./legacy\n"), 0o600))
	runner, warnings, err := extension.Load(root, "")
	require.NoError(t, err)
	t.Cleanup(runner.Close)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Message, "entry is required")
	assert.Empty(t, runner.Loaded())
}

func TestOpenAIProxyStreamsTranslatedRequest(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "/v1/chat/completions", req.URL.Path)
		assert.Equal(t, "Bearer test-key", req.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(req.Body).Decode(&captured))
		w.Header().Set("Content-Type", "text/event-stream")
		for _, frame := range openAIProxyFrames {
			fmt.Fprint(w, frame)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("PHI_OPENAI_BASE_URL", server.URL+"/v1/")
	t.Setenv("PHI_OPENAI_API_KEY", "test-key")
	t.Setenv("PHI_OPENAI_MODEL", "upstream-model")
	t.Setenv("PHI_OPENAI_MOCK", "")

	runner, warnings := loadLocalExtensions(t)
	require.Empty(t, warnings)

	route, ok := runner.LookupModel("openai-proxy")
	require.True(t, ok)
	messages := []byte(`[
		{"role":"user","content":"what is here","images":[{"data":"aGk=","mimeType":"image/png"}]},
		{"role":"assistant","content":"","reasoning_content":"drop me","tool_calls":[{"index":0,"id":"call_0","type":"function","function":{"name":"bash","arguments":"{}"}}]},
		{"role":"tool","content":"done","tool_call_id":"call_0"}
	]`)
	tools := []byte(`[{"name":"bash","description":"run","parameters":null}]`)
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{
		Model: "openai-proxy", SystemPrompt: "be brief", MessagesJSON: messages, ToolsJSON: tools,
	})
	require.NoError(t, err)
	var events []ext.ModelStreamEvent
	for event, err := range stream {
		require.NoError(t, err)
		events = append(events, event)
	}

	assert.Equal(t, "upstream-model", captured["model"])
	assert.Equal(t, true, captured["stream"])
	assert.Equal(t, map[string]any{"include_usage": true}, captured["stream_options"])

	sent := captured["messages"].([]any)
	require.Len(t, sent, 4)
	assert.Equal(t, map[string]any{"role": "system", "content": "be brief"}, sent[0])

	user := sent[1].(map[string]any)
	parts := user["content"].([]any)
	require.Len(t, parts, 2)
	assert.Equal(t, "what is here", parts[0].(map[string]any)["text"])
	assert.Equal(
		t,
		"data:image/png;base64,aGk=",
		parts[1].(map[string]any)["image_url"].(map[string]any)["url"],
	)

	assistant := sent[2].(map[string]any)
	assert.NotContains(t, assistant, "reasoning_content")
	call := assistant["tool_calls"].([]any)[0].(map[string]any)
	assert.Equal(t, "call_0", call["id"])
	assert.NotContains(t, call, "index")

	assert.Equal(t, "done", sent[3].(map[string]any)["content"])
	assert.Equal(t, "call_0", sent[3].(map[string]any)["tool_call_id"])

	tool := captured["tools"].([]any)[0].(map[string]any)
	assert.Equal(t, "function", tool["type"])
	fn := tool["function"].(map[string]any)
	assert.Equal(t, "bash", fn["name"])
	assert.Equal(t, map[string]any{"type": "object", "properties": map[string]any{}}, fn["parameters"])

	require.Len(t, events, 6)
	assert.Equal(t, "plan", events[0].Reasoning)
	assert.Equal(t, "hel", events[1].Content)
	assert.JSONEq(
		t,
		`[{"index":0,"id":"call_1","type":"function","function":{"name":"bash","arguments":"{\"command\":"}}]`,
		string(events[2].ToolCalls),
	)
	assert.JSONEq(t, `[{"index":0,"function":{"arguments":"\"ls\"}"}}]`, string(events[3].ToolCalls))
	assert.JSONEq(
		t,
		`{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}`,
		string(events[4].UsageJSON),
	)
	assert.Equal(t, "done", events[5].Type)
}

func TestOpenAIProxyFailsOnUpstreamErrorChunk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"error":{"message":"bad key"}}`+"\n\n")
	}))
	t.Cleanup(server.Close)
	t.Setenv("PHI_OPENAI_BASE_URL", server.URL)
	t.Setenv("PHI_OPENAI_MODEL", "upstream-model")
	t.Setenv("PHI_OPENAI_MOCK", "")

	runner, warnings := loadLocalExtensions(t)
	require.Empty(t, warnings)
	route, ok := runner.LookupModel("openai-proxy")
	require.True(t, ok)
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{
		Model: "openai-proxy", MessagesJSON: []byte(`[{"role":"user","content":"hi"}]`),
	})
	require.NoError(t, err)
	var got error
	for _, err := range stream {
		got = err
	}
	require.ErrorContains(t, got, "upstream error: bad key")
}

// A missing PHI_OPENAI_MODEL fails the load, and the failure stays queryable so
// the palette can show it instead of a model that silently never appeared.
func TestOpenAIProxyWithoutUpstreamModelFailsLoad(t *testing.T) {
	t.Setenv("PHI_OPENAI_MODEL", "")
	t.Setenv("PHI_OPENAI_MOCK", "")
	runner, warnings := loadLocalExtensions(t)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Message, "PHI_OPENAI_MODEL")
	_, ok := runner.LookupModel("openai-proxy")
	assert.False(t, ok)
	assert.Equal(t, core.FiberFailed, runner.ListExtensions()["openai-proxy"])
	failures := runner.Failures()
	require.Len(t, failures, 1)
	assert.Contains(t, failures[0].Message, "PHI_OPENAI_MODEL")
	assert.Empty(t, runner.Loaded())
}

// PHI_OPENAI_MOCK=1 serves a canned reply with no upstream call, so the plugin
// can be tried in the TUI without a key or network.
func TestOpenAIProxyMockStream(t *testing.T) {
	t.Setenv("PHI_OPENAI_MODEL", "")
	t.Setenv("PHI_OPENAI_MOCK", "1")
	runner, warnings := loadLocalExtensions(t)
	require.Empty(t, warnings)
	route, ok := runner.LookupModel("openai-proxy")
	require.True(t, ok)
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{
		Model:        "openai-proxy",
		MessagesJSON: []byte(`[{"role":"user","content":"hello there"}]`),
	})
	require.NoError(t, err)
	var content, reasoning string
	var done bool
	for event, err := range stream {
		require.NoError(t, err)
		content += event.Content
		reasoning += event.Reasoning
		done = done || event.Type == "done"
	}
	assert.Equal(t, "mock: no upstream call", reasoning)
	assert.Equal(t, "hello there (mock)", content)
	assert.True(t, done)
}
