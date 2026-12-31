package kinds

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
	"github.com/pulseaiclub/phi/internal/plugin/lua"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

// ChatModel is a plugin-served model: instead of an HTTP endpoint, a Lua
// stream(request, emit) function produces the model's event stream. The host
// wraps it as a regular llm.ChatClient, so the agent loop, TUI transcript, and
// compaction all treat it like any other model.
type ChatModel struct {
	Config core.ModelConfig

	runtime *pluginruntime.PluginRuntime
	stream  lug.Value
}

var chatFields = map[string]bool{
	"id": true, "context_window": true, "max_tokens": true,
	"image_enabled": true, "stream": true,
}

// parseChat validates one plugin.chat{...} declaration. Errors surface as
// setup-phase diagnostics: a bad declaration contributes nothing.
func parseChat(table *lug.Table, runtime *pluginruntime.PluginRuntime) (ChatModel, error) {
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || !chatFields[name] {
			return ChatModel{}, fmt.Errorf("chat model has unknown field %q", name)
		}
	}
	// The id is the full model name users select, so colons stay legal
	// (Ollama-style tags) but the registry separators '/' and whitespace do not.
	id, ok := lug.AsString(table.Get(lug.String("id")))
	if !ok || id == "" || id != strings.TrimSpace(id) || strings.ContainsAny(id, " \t\r\n/") {
		return ChatModel{}, errors.New("chat model id must be a non-empty string without '/' or whitespace")
	}
	window, err := lua.PositiveInt(table.Get(lug.String("context_window")), "context_window")
	if err != nil {
		return ChatModel{}, err
	}
	tokens, err := lua.PositiveInt(table.Get(lug.String("max_tokens")), "max_tokens")
	if err != nil {
		return ChatModel{}, err
	}
	if tokens > window {
		return ChatModel{}, errors.New("max_tokens cannot exceed context_window")
	}
	image := false
	if value := table.Get(lug.String("image_enabled")); !value.IsNil() {
		var ok bool
		image, ok = lug.AsBool(value)
		if !ok {
			return ChatModel{}, errors.New("image_enabled must be a boolean")
		}
	}
	stream := table.Get(lug.String("stream"))
	if stream.Type() != "function" {
		return ChatModel{}, errors.New("chat model stream must be a function")
	}
	return ChatModel{
		Config: core.ModelConfig{
			Name:          id,
			ContextWindow: window,
			MaxTokens:     tokens,
			ImageEnabled:  image,
		},
		runtime: runtime,
		stream:  stream,
	}, nil
}

// ParseChat adapts the chat parser for callers across the package boundary.
func ParseChat(table *lug.Table, runtime *pluginruntime.PluginRuntime) (ChatModel, error) {
	return parseChat(table, runtime)
}

// Client builds the llm.ChatClient serving this model: Stream drives the Lua
// stream function, Compact reuses it for summarization prompts. defs and
// system are the tool schemas and system prompt of the engine being assembled.
func (m ChatModel) Client(defs []core.ToolDefinition, system string) llm.ChatClient {
	return &chatClient{
		model:  m,
		defs:   append([]core.ToolDefinition(nil), defs...),
		system: system,
	}
}
