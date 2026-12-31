package agent

import (
	"context"
	"iter"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
	modelcfg "github.com/pulseaiclub/phi/internal/project/model"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

type recordingClient struct {
	streams int
}

func (c *recordingClient) Stream(_ context.Context, _ []core.Message) iter.Seq2[core.StreamEvent, error] {
	c.streams++
	return func(yield func(core.StreamEvent, error) bool) {
		yield(core.StreamEvent{
			Type:  core.StreamEventTypeDone,
			Final: &core.Message{Role: core.RoleAssistant, Content: "plugin reply"},
		}, nil)
	}
}

func (*recordingClient) Compact(_ context.Context, _ llm.CompactRequest) (llm.CompactResult, error) {
	return llm.CompactResult{Text: "plugin summary"}, nil
}

// A registered chat client replaces the standard provider client for that
// model name, so plugin-served models stream through the real engine loop.
// The selection happens inside NewParentEngine — the assembly every parent
// entrypoint uses — not in the test.
func TestAssembleUsesRegisteredChatClientForPluginModels(t *testing.T) {
	t.Cleanup(modelcfg.ResetModels)
	require.NoError(t, modelcfg.RegisterModels([]core.ModelConfig{{Name: "echo"}}))
	client := &recordingClient{}
	require.NoError(t, modelcfg.RegisterChatClient("echo", func([]core.ToolDefinition, string) llm.ChatClient {
		return client
	}))

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	engine, err := NewParentEngine(core.ModelConfig{Name: "echo"}, sess, nil, nil, nil)
	require.NoError(t, err)
	require.Same(t, client, engine.client, "registered factory replaces the provider client")

	var reply string
	for event, loopErr := range engine.Loop(t.Context(), "hi", LoopOpts{}) {
		require.NoError(t, loopErr)
		if update, ok := event.(session.AssistantMessageUpdate); ok && update.Message.State == session.StateComplete {
			reply = update.Message.Text
		}
	}
	assert.Equal(t, "plugin reply", reply)
	assert.Equal(t, 1, client.streams)

	sess2, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	unbound, err := NewParentEngine(core.ModelConfig{Name: "unbound"}, sess2, nil, nil, nil)
	require.NoError(t, err)
	require.NotSame(t, client, unbound.client)
}

// NewParentEngine must append the registered plugin tools to both the default
// set and a narrowed builtin, or a plugin tool silently vanishes for parents.
func TestParentToolsAppendRegisteredExtraTools(t *testing.T) {
	t.Cleanup(tools.ResetExtraTools)

	base := tools.DefaultTools(nil)
	require.NoError(t, tools.RegisterExtraTools([]tooldef.Tool{
		tooldef.NewTool(tooldef.WithDefinition(core.ToolDefinition{Name: "echo"})),
	}))
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)

	full, err := NewParentEngine(testModel, sess, nil, nil, nil)
	require.NoError(t, err)
	assert.Contains(t, full.executor.registry, "echo")
	assert.Len(t, full.executor.registry, len(base)+1)

	narrowed, err := NewParentEngine(testModel, sess, nil, nil, base[:2])
	require.NoError(t, err)
	assert.Contains(t, narrowed.executor.registry, "echo")
	assert.Len(t, narrowed.executor.registry, 3)
}
