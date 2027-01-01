package loader

import (
	"context"
	"iter"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/plugin/kinds"
)

func TestPluginChatParsesConfigAndStreamsEvents(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "chat", `
local M = { id = "chat", api = 1 }
M.setup = function(plugin)
  plugin.chat({
    id = "echo",
    context_window = 128000,
    max_tokens = 8192,
    image_enabled = true,
    stream = function(request, emit)
      emit({ reasoning = "thinking " })
      emit({ content = "hello " })
      emit({ content = "world" })
      emit({ usage = { prompt_tokens = 3, completion_tokens = 2, total_tokens = 5 } })
    end,
  })
end
return M
`)
	snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: "chat", Root: "chat"}})
	require.NoError(t, err)
	require.Empty(t, snapshot.Diagnostics)
	require.Len(t, snapshot.ChatModels(), 1)
	model := snapshot.ChatModels()[0]
	assert.Equal(t, "echo", model.Config.Name)
	assert.Equal(t, 128000, model.Config.ContextWindow)
	assert.Equal(t, 8192, model.Config.MaxTokens)
	assert.True(t, model.Config.ImageEnabled)

	var events []core.StreamEvent
	var streamErr error
	for event, err := range model.Client(nil, "sys").Stream(t.Context(), []core.Message{
		{Role: core.RoleUser, Content: "hi"},
	}) {
		if err != nil {
			streamErr = err
			break
		}
		events = append(events, event)
	}
	require.NoError(t, streamErr)
	require.Len(t, events, 4)
	for _, event := range events[:3] {
		assert.Equal(t, core.StreamEventTypeDelta, event.Type)
	}
	assert.Equal(t, "thinking ", events[0].Delta.ReasoningContent)
	assert.Equal(t, "hello ", events[1].Delta.Content)
	assert.Equal(t, "world", events[2].Delta.Content)

	done := events[3]
	assert.Equal(t, core.StreamEventTypeDone, done.Type)
	require.NotNil(t, done.Final)
	assert.Equal(t, core.RoleAssistant, done.Final.Role)
	assert.Equal(t, "hello world", done.Final.Content)
	assert.Equal(t, "thinking ", done.Final.ReasoningContent)
	assert.Equal(t, 3, done.Final.Usage.PromptTokens)
	assert.Equal(t, 2, done.Final.Usage.CompletionTokens)
	assert.Equal(t, 5, done.Final.Usage.TotalTokens)
}

func TestPluginChatRequestCarriesSystemMessagesAndTools(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "probe", `
local M = { id = "probe", api = 1 }
M.setup = function(plugin)
  plugin.chat({
    id = "probe",
    context_window = 1000,
    max_tokens = 100,
    stream = function(request, emit)
      emit({ content = request.system_prompt ..
        "|" .. request.messages[1].role ..
        "|" .. request.messages[1].content ..
        "|" .. tostring(request.messages[1].tool_call_id or "-") ..
        "|" .. tostring(request.messages[2].tool_calls[1].name or "-") ..
        "|" .. tostring(request.messages[2].tool_calls[1].arguments or "-") ..
        "|" .. tostring(request.messages[3].images[1].mime_type or "-") ..
        "|" .. #request.messages ..
        "|" .. #request.tools ..
        "|" .. request.tools[1].name ..
        "|" .. tostring(request.tools[1].parameters.properties.mode.enum[1]) ..
        "|" .. tostring(request.tools[2].parameters)
      })
      emit({ usage = { prompt_tokens = 1, completion_tokens = 1, total_tokens = 2 } })
    end,
  })
end
return M
`)
	snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: "probe", Root: "probe"}})
	require.NoError(t, err)
	require.Len(t, snapshot.ChatModels(), 1)
	client := snapshot.ChatModels()[0].Client(
		[]core.ToolDefinition{
			{Name: "read", Description: "read a file", Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"path": map[string]any{"type": "string"},
					// Built-in schemas carry []string values (enums); the
					// converter must not choke on them.
					"mode": map[string]any{"type": "string", "enum": []string{"fast", "slow"}},
				},
				Required: []string{"path"},
			}},
			{Name: "ping", Description: "no params"},
		},
		"be brief",
	)
	var text string
	for event, err := range client.Stream(t.Context(), []core.Message{
		{Role: core.RoleUser, Content: "hi", ToolCallID: "call-1"},
		{Role: core.RoleAssistant, ToolCalls: []core.ToolCall{{
			ID: "call-1", Type: "function",
			Function: core.Function{Name: "read", Arguments: `{"path":"a.go"}`},
		}}},
		{Role: core.RoleUser, Content: "", Images: []core.Image{{Data: "Zm9v", MimeType: "image/png"}}},
	}) {
		require.NoError(t, err)
		if event.Type == core.StreamEventTypeDone {
			text = event.Final.Content
		}
	}
	assert.Equal(t, strings.Join([]string{
		"be brief",
		"user", "hi", "call-1",
		"read", `{"path":"a.go"}`,
		"image/png",
		"3", "2", "read", "fast", "nil",
	}, "|"), text)
}

func TestPluginChatToolCallsRideTheFinalMessage(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "caller", `
local M = { id = "caller", api = 1 }
M.setup = function(plugin)
  plugin.chat({
    id = "caller",
    context_window = 1000,
    max_tokens = 100,
    stream = function(request, emit)
      emit({ tool_calls = {
        { id = "call-1", name = "read", arguments = '{"path":"a.go"}' },
        { id = "call-2", name = "ls", arguments = '{}' },
      } })
    end,
  })
end
return M
`)
	snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: "caller", Root: "caller"}})
	require.NoError(t, err)
	client := snapshot.ChatModels()[0].Client(nil, "")

	var events []core.StreamEvent
	for event, err := range client.Stream(t.Context(), []core.Message{{Role: core.RoleUser, Content: "hi"}}) {
		require.NoError(t, err)
		events = append(events, event)
	}
	require.Len(t, events, 1)
	require.NotNil(t, events[0].Final)
	final := events[0].Final
	require.Len(t, final.ToolCalls, 2)
	assert.Equal(t, "call-1", final.ToolCalls[0].ID)
	assert.Equal(t, "function", final.ToolCalls[0].Type)
	assert.Equal(t, "read", final.ToolCalls[0].Function.Name)
	assert.JSONEq(t, `{"path":"a.go"}`, final.ToolCalls[0].Function.Arguments)
	assert.Equal(t, "ls", final.ToolCalls[1].Function.Name)
}

func TestPluginChatRejectsInvalidDeclarations(t *testing.T) {
	cases := map[string]string{
		"unknown-field": `plugin.chat({ id = "x", context_window = 10, max_tokens = 5, stream = function() end, bogus = 1 })`,
		"missing-id":    `plugin.chat({ context_window = 10, max_tokens = 5, stream = function() end })`,
		"empty-id":      `plugin.chat({ id = "", context_window = 10, max_tokens = 5, stream = function() end })`,
		"slash-id":      `plugin.chat({ id = "a/b", context_window = 10, max_tokens = 5, stream = function() end })`,
		"zero-window":   `plugin.chat({ id = "x", context_window = 0, max_tokens = 5, stream = function() end })`,
		"max-over-window": `plugin.chat(
			{ id = "x", context_window = 10, max_tokens = 11, stream = function() end })`,
		"missing-stream":  `plugin.chat({ id = "x", context_window = 10, max_tokens = 5 })`,
		"stream-not-func": `plugin.chat({ id = "x", context_window = 10, max_tokens = 5, stream = "no" })`,
		"bad-image-flag":  `plugin.chat({ id = "x", context_window = 10, max_tokens = 5, image_enabled = "yes", stream = function() end })`,
	}
	for name, declaration := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writePlugin(t, root, "bad", `
local M = { id = "bad", api = 1 }
M.setup = function(plugin)
  `+declaration+`
end
return M
`)
			snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: "bad", Root: "bad"}})
			require.NoError(t, err)
			assert.Empty(t, snapshot.ChatModels())
			require.Len(t, snapshot.Diagnostics, 1)
			assert.Equal(t, "setup", snapshot.Diagnostics[0].Phase)
			assert.Error(t, snapshot.Diagnostics[0].Err)
		})
	}
}

func TestPluginDuplicateChatModelsDiscardConflictingPlugins(t *testing.T) {
	root := t.TempDir()
	chat := `
local M = { id = "PLUGIN", api = 1 }
M.setup = function(plugin)
  plugin.chat({ id = "shared", context_window = 10, max_tokens = 5, stream = function() end })
end
return M
`
	writePlugin(t, root, "one", strings.ReplaceAll(chat, "PLUGIN", "one"))
	writePlugin(t, root, "two", strings.ReplaceAll(chat, "PLUGIN", "two"))

	snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{
		{Name: "one", Root: "one"}, {Name: "two", Root: "two"},
	})
	require.NoError(t, err)
	assert.Empty(t, snapshot.ChatModels())
	require.Len(t, snapshot.Diagnostics, 2)
	for _, diagnostic := range snapshot.Diagnostics {
		assert.Equal(t, "register", diagnostic.Phase)
		assert.Contains(t, diagnostic.Err.Error(), `duplicate chat model id "shared"`)
	}
}

func TestPluginChatEmitValidationFailsTheStream(t *testing.T) {
	cases := map[string]string{
		"zero-arguments":     `emit()`,
		"multiple-arguments": `emit({ content = "a" }, { content = "b" })`,
		"not-a-table":        `emit("no")`,
		"empty":              `emit({})`,
		"unknown-field":      `emit({ text = "no" })`,
		"two-fields":         `emit({ content = "a", reasoning = "b" })`,
		"empty-content":      `emit({ content = "" })`,
		"content-number":     `emit({ content = 1 })`,
		"empty-reasoning":    `emit({ reasoning = "" })`,
		"usage-not-table":    `emit({ usage = "x" })`,
		"usage-missing":      `emit({ usage = { prompt_tokens = 1, completion_tokens = 1 } })`,
		"usage-negative":     `emit({ usage = { prompt_tokens = -1, completion_tokens = 1, total_tokens = 0 } })`,
		"usage-extra":        `emit({ usage = { prompt_tokens = 1, completion_tokens = 1, total_tokens = 2, cached = 1 } })`,
		"tool-call-missing":  `emit({ tool_calls = { { id = "c", arguments = "{}" } } })`,
		"tool-call-bad-json": `emit({ tool_calls = { { id = "c", name = "read", arguments = "{" } } })`,
		"tool-call-unknown":  `emit({ tool_calls = { { id = "c", name = "read", arguments = "{}", bogus = 1 } } })`,
	}
	for name, emitCall := range cases {
		t.Run(name, func(t *testing.T) {
			model := loadChatModel(t, `
M.setup = function(plugin)
  plugin.chat({
    id = "bad-emit", context_window = 10, max_tokens = 5,
    stream = function(request, emit) `+emitCall+` end,
  })
end`)
			_, err := collectStream(t, model)
			require.Error(t, err)
		})
	}
}

func TestPluginChatEmitErrorsAreCatchable(t *testing.T) {
	model := loadChatModel(t, `
M.setup = function(plugin)
  plugin.chat({
    id = "caught-errors", context_window = 10, max_tokens = 5,
    stream = function(request, emit)
      local ok, err = pcall(emit)
      assert(not ok and type(err) == "string")
      ok, err = pcall(emit, { content = 1 })
      assert(not ok and type(err) == "string")
      assert(select("#", emit({ content = "recovered" })) == 1)
    end,
  })
end`)
	events, err := collectStream(t, model)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "recovered", events[0].Delta.Content)
	require.NotNil(t, events[1].Final)
	assert.Equal(t, "recovered", events[1].Final.Content)
}

func TestPluginChatLuaErrorFailsTheStream(t *testing.T) {
	model := loadChatModel(t, `
M.setup = function(plugin)
  plugin.chat({
    id = "errors", context_window = 10, max_tokens = 5,
    stream = function(request, emit)
      emit({ content = "partial" })
      error("boom")
    end,
  })
end`)
	var events []core.StreamEvent
	var streamErr error
	for event, err := range model.Client(nil, "").Stream(t.Context(), []core.Message{{Role: core.RoleUser, Content: "hi"}}) {
		if err != nil {
			streamErr = err
			break
		}
		events = append(events, event)
	}
	require.Error(t, streamErr)
	assert.ErrorContains(t, streamErr, "boom")
	for _, event := range events {
		assert.NotEqual(t, core.StreamEventTypeDone, event.Type, "no done event after failure")
	}
}

func TestPluginChatStreamHonoursContextCancellation(t *testing.T) {
	model := loadChatModel(t, `
M.setup = function(plugin)
  plugin.chat({
    id = "cancelled", context_window = 10, max_tokens = 5,
    stream = function(request, emit) emit({ content = "never" }) end,
  })
end`)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client := model.Client(nil, "")
	_, err := collectEvents(client.Stream(ctx, []core.Message{{Role: core.RoleUser, Content: "hi"}}))
	require.ErrorIs(t, err, context.Canceled)
}

func TestPluginChatClientCompactsByAccumulatingContent(t *testing.T) {
	model := loadChatModel(t, `
M.setup = function(plugin)
  plugin.chat({
    id = "compact", context_window = 10, max_tokens = 5,
    stream = function(request, emit)
      emit({ content = "  summary " })
      emit({ content = "text  " })
      emit({ usage = { prompt_tokens = 1, completion_tokens = 1, total_tokens = 2 } })
    end,
  })
end`)
	result, err := model.Client(nil, "").Compact(t.Context(), llm.CompactRequest{Prompt: "summarize this"})
	require.NoError(t, err)
	assert.Equal(t, "summary text", result.Text)
	assert.False(t, result.Truncated)
}

func TestPluginChatStoppedConsumerDoesNotWedgeTheRuntime(t *testing.T) {
	model := loadChatModel(t, `
M.setup = function(plugin)
  plugin.chat({
    id = "stopper", context_window = 10, max_tokens = 5,
    stream = function(request, emit)
      for i = 1, 100 do emit({ content = tostring(i) }) end
      emit({ usage = { prompt_tokens = 1, completion_tokens = 1, total_tokens = 2 } })
    end,
  })
end`)
	// Stop consuming after the first delta: the iterator must still drain the
	// Lua call to completion, then keep the runtime usable.
	var first *core.StreamEvent
	for event, err := range model.Client(nil, "").Stream(t.Context(), []core.Message{{Role: core.RoleUser, Content: "hi"}}) {
		require.NoError(t, err)
		first = &event
		break
	}
	require.NotNil(t, first)
	assert.Equal(t, core.StreamEventTypeDelta, first.Type)
	assert.Equal(t, "1", first.Delta.Content)

	// Reuse the same model and runtime: no emit may be left blocked.
	events, err := collectStream(t, model)
	require.NoError(t, err)
	require.Len(t, events, 101)
	var want strings.Builder
	for i, event := range events[:100] {
		text := strconv.Itoa(i + 1)
		assert.Equal(t, core.StreamEventTypeDelta, event.Type)
		assert.Equal(t, text, event.Delta.Content)
		want.WriteString(text)
	}
	done := events[100]
	assert.Equal(t, core.StreamEventTypeDone, done.Type)
	require.NotNil(t, done.Final)
	assert.Equal(t, core.RoleAssistant, done.Final.Role)
	assert.Equal(t, want.String(), done.Final.Content)
	assert.Equal(t, 1, done.Final.Usage.PromptTokens)
	assert.Equal(t, 1, done.Final.Usage.CompletionTokens)
	assert.Equal(t, 2, done.Final.Usage.TotalTokens)
}

func loadChatModel(t *testing.T, setup string) kinds.ChatModel {
	t.Helper()
	root := t.TempDir()
	writePlugin(t, root, "chat-model", `
local M = { id = "chat-model", api = 1 }
`+setup+`
return M
`)
	snapshot, err := NewPluginManager(root).Load(
		t.Context(), []discover.Package{{Name: "chat-model", Root: "chat-model"}},
	)
	require.NoError(t, err)
	require.Empty(t, snapshot.Diagnostics)
	require.Len(t, snapshot.ChatModels(), 1)
	return snapshot.ChatModels()[0]
}

func collectStream(t *testing.T, model kinds.ChatModel) ([]core.StreamEvent, error) {
	t.Helper()
	return collectEvents(model.Client(nil, "").Stream(
		t.Context(), []core.Message{{Role: core.RoleUser, Content: "hi"}}))
}

func collectEvents(seq iter.Seq2[core.StreamEvent, error]) ([]core.StreamEvent, error) {
	var events []core.StreamEvent
	for event, err := range seq {
		if err != nil {
			return events, err
		}
		events = append(events, event)
	}
	return events, nil
}
