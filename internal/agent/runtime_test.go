package agent

import (
	"context"
	"iter"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent/prompt"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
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
func TestAssembleUsesRegisteredChatClientForPluginModels(t *testing.T) {
	t.Cleanup(modelcfg.ResetModels)
	require.NoError(t, modelcfg.RegisterModels([]core.ModelConfig{{Name: "echo"}}))
	client := &recordingClient{}
	require.NoError(t, modelcfg.RegisterChatClient("echo", func([]core.ToolDefinition, string) llm.ChatClient {
		return client
	}))

	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	defs := tooldef.Definitions(tools.DefaultTools(nil))
	system := prompt.Build(sess.Cwd(), nil, false, "", 0, nil)
	var chat llm.ChatClient = llmclient.NewClient(core.ModelConfig{Name: "echo"}, modelcfg.HooksForConfig(core.ModelConfig{Name: "echo"}), defs, system)
	if factory, ok := modelcfg.ClientForConfig(core.ModelConfig{Name: "echo"}); ok {
		chat = factory(defs, system)
	}
	engine, err := NewEngine(
		core.ModelConfig{Name: "echo"},
		sess,
		chat,
		NewExecutor(tooldef.NewRegistry(tools.DefaultTools(nil)), sess.Cwd()),
	)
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
	cfg := core.ModelConfig{Name: "unbound"}
	defs2 := tooldef.Definitions(tools.DefaultTools(nil))
	system2 := prompt.Build(sess2.Cwd(), nil, false, "", 0, nil)
	unbound, err := NewEngine(
		cfg,
		sess2,
		llmclient.NewClient(cfg, modelcfg.HooksForConfig(cfg), defs2, system2),
		NewExecutor(tooldef.NewRegistry(tools.DefaultTools(nil)), sess2.Cwd()),
	)
	require.NoError(t, err)
	require.NotSame(t, client, unbound.client)
}

func TestParentToolsAppendRegisteredExtraTools(t *testing.T) {
	t.Cleanup(tools.ResetExtraTools)

	base := tools.DefaultTools(nil)
	baseWithExtras := append([]tooldef.Tool(nil), base...)
	baseWithExtras = append(baseWithExtras, tools.ExtraTools()...)
	require.NoError(t, tools.RegisterExtraTools([]tooldef.Tool{
		tooldef.NewTool(tooldef.WithDefinition(core.ToolDefinition{Name: "echo"})),
	}))

	names := func(list []tooldef.Tool) []string {
		out := make([]string, 0, len(list))
		for _, tool := range list {
			out = append(out, tool.Definition.Name)
		}
		return out
	}
	withExtras := append([]tooldef.Tool(nil), base...)
	withExtras = append(withExtras, tools.ExtraTools()...)
	assert.Contains(t, names(withExtras), "echo")
	assert.Len(t, withExtras, len(baseWithExtras)+1)

	narrowed := append([]tooldef.Tool(nil), base[:2]...)
	narrowed = append(narrowed, tools.ExtraTools()...)
	assert.Contains(t, names(narrowed), "echo")
	assert.Len(t, narrowed, 3)
}
