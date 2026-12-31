package model

import (
	"context"
	"iter"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
)

func TestRegisterModelsMakesNamesResolvable(t *testing.T) {
	t.Cleanup(ResetModels)
	err := RegisterModels([]core.ModelConfig{{
		Name:          "ollama/qwen3-coder",
		BaseURL:       "http://localhost:11434/v1",
		API:           core.OpenAI,
		ContextWindow: 262144,
		MaxTokens:     8192,
	}})
	require.NoError(t, err)

	p, ok := Lookup("ollama/qwen3-coder")
	require.True(t, ok)
	assert.Equal(t, core.OpenAI, p.Config.API)
	assert.Equal(t, "http://localhost:11434/v1", p.Config.BaseURL)
	assert.Equal(t, 262144, p.Config.ContextWindow)

	// Case-insensitive like the preset catalog, with the asked name preserved.
	p, ok = Lookup("Ollama/Qwen3-Coder")
	require.True(t, ok)
	assert.Equal(t, "Ollama/Qwen3-Coder", p.Config.Name)

	// No preset binding keeps the registered connection defaults.
	p, ok = LookupBound("", "ollama/qwen3-coder")
	require.True(t, ok)
	assert.Equal(t, "http://localhost:11434/v1", p.Config.BaseURL)

	assert.Len(t, ExtraModels(), 1)
}

func TestRegisterModelsRejectsCollisions(t *testing.T) {
	t.Cleanup(ResetModels)
	builtin := presets[0].Config.Name

	err := RegisterModels([]core.ModelConfig{{Name: builtin, API: core.OpenAI}})
	require.ErrorContains(t, err, "shadows built-in preset")
	assert.Empty(t, extraModels)

	err = RegisterModels([]core.ModelConfig{
		{Name: "prov/a", API: core.OpenAI},
		{Name: "prov/a", API: core.Gemini},
	})
	require.ErrorContains(t, err, "duplicate model name")
	assert.Empty(t, extraModels)

	err = RegisterModels([]core.ModelConfig{{Name: "   ", API: core.OpenAI}})
	require.ErrorContains(t, err, "name is required")
	assert.Empty(t, extraModels)
}

func TestRegisterModelsIsAtomic(t *testing.T) {
	t.Cleanup(ResetModels)
	// A collision anywhere in the batch registers nothing from it.
	err := RegisterModels([]core.ModelConfig{
		{Name: "prov/good", API: core.OpenAI, BaseURL: "http://localhost:1/v1"},
		{Name: "prov/good", API: core.Gemini},
	})
	require.ErrorContains(t, err, "duplicate model name")
	assert.Empty(t, extraModels)
	assert.False(t, func() bool { _, ok := Lookup("prov/good"); return ok }())
}

func TestRegisterChatClientBindsFactoriesToModelNames(t *testing.T) {
	t.Cleanup(ResetModels)
	require.NoError(t, RegisterModels([]core.ModelConfig{{Name: "echo", ContextWindow: 100}}))

	assert.ErrorContains(t, RegisterChatClient("", stubChatFactory), "name is required")
	assert.ErrorContains(t, RegisterChatClient("echo", nil), "is required")
	require.NoError(t, RegisterChatClient("echo", stubChatFactory))
	// Lookup is case-insensitive, so the client binding matches it.
	assert.ErrorContains(t, RegisterChatClient("ECHO", stubChatFactory), "already registered")

	factory, ok := ClientForConfig(core.ModelConfig{Name: "ECHO"})
	require.True(t, ok)
	assert.NotNil(t, factory(nil, ""))

	_, ok = ClientForConfig(core.ModelConfig{Name: "other"})
	assert.False(t, ok)

	ResetModels()
	_, ok = ClientForConfig(core.ModelConfig{Name: "echo"})
	assert.False(t, ok, "ResetModels clears chat client bindings")
}

func stubChatFactory(defs []core.ToolDefinition, system string) llm.ChatClient {
	return stubChatClient{id: system + "/" + strconv.Itoa(len(defs))}
}

type stubChatClient struct {
	id string
}

func (s stubChatClient) Stream(
	_ context.Context, _ []core.Message,
) iter.Seq2[core.StreamEvent, error] {
	return func(yield func(core.StreamEvent, error) bool) {
		yield(core.StreamEvent{Type: core.StreamEventTypeDone, Final: &core.Message{Content: s.id}}, nil)
	}
}

func (s stubChatClient) Compact(_ context.Context, _ llm.CompactRequest) (llm.CompactResult, error) {
	return llm.CompactResult{Text: s.id}, nil
}
