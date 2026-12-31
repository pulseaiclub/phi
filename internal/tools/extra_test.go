package tools

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func extraTool(name string) tooldef.Tool {
	return tooldef.NewTool(tooldef.WithDefinition(core.ToolDefinition{
		Name:        name,
		Description: "extra " + name,
	}))
}

func TestRegisterExtraToolsAppendsToParents(t *testing.T) {
	t.Cleanup(ResetExtraTools)
	require.NoError(t, RegisterExtraTools([]tooldef.Tool{
		extraTool("echo"), extraTool("deploy"),
	}))
	names := func() []string {
		out := make([]string, 0, 2)
		for _, tool := range ExtraTools() {
			out = append(out, tool.Definition.Name)
		}
		return out
	}
	assert.Equal(t, []string{"echo", "deploy"}, names())

	// Extras ride along when --tools narrows the built-in set: the base list
	// is the caller's, extras are appended by CoreTools.
	base := DefaultTools(nil)
	assert.NotContains(t, toolNames(DefaultTools(nil)), "echo")

	ResetExtraTools()
	assert.Empty(t, ExtraTools())
	assert.Len(t, base, len(DefaultTools(nil)))
}

func toolNames(tools []tooldef.Tool) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		out = append(out, tool.Definition.Name)
	}
	return out
}

func TestRegisterExtraToolsIsAtomic(t *testing.T) {
	t.Cleanup(ResetExtraTools)
	require.NoError(t, RegisterExtraTools([]tooldef.Tool{extraTool("echo")}))

	assert.ErrorContains(t, RegisterExtraTools([]tooldef.Tool{extraTool("")}), "name is required")
	assert.ErrorContains(t, RegisterExtraTools([]tooldef.Tool{extraTool("read")}), "shadows a built-in tool")
	assert.ErrorContains(t, RegisterExtraTools([]tooldef.Tool{extraTool("ECHO")}), "already registered")
	assert.ErrorContains(t, RegisterExtraTools([]tooldef.Tool{extraTool("x"), extraTool("x")}), "duplicate tool name")

	assert.Equal(t, []string{"echo"}, toolNames(ExtraTools()), "failed batches register nothing")
}
