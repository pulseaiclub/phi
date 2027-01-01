package loader

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func TestPluginToolsExposeSchemaAndInvoke(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "tools", `
local M = { id = "tools", api = 1 }
M.setup = function(plugin)
  plugin.tool({
    name = "echo", description = "echo value", readable = true,
    input = {
      value = plugin.schema.string("the value"),
      mode = plugin.schema.enum({"fast", "slow"}, "mode", {optional = true}),
    },
    run = function(input)
      return input.value
    end,
  })
end
return M
`)

	snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: "tools", Root: "tools"}})
	require.NoError(t, err)
	require.Len(t, snapshot.Runtimes, 1)
	require.Len(t, snapshot.Tools(), 1)
	require.Empty(t, snapshot.Diagnostics)
	tool := snapshot.Tools()[0]
	assert.Equal(t, "echo", tool.Definition.Name)
	assert.Equal(t, "echo value", tool.Definition.Description)
	assert.True(t, tool.Definition.Readable)
	require.NotNil(t, tool.Definition.Params)
	assert.Equal(t, "object", tool.Definition.Params.Type)
	assert.Equal(t, []string{"value"}, tool.Definition.Params.Required)
	assert.Equal(t, map[string]any{
		"type":        "string",
		"description": "the value",
	}, tool.Definition.Params.Properties["value"])
	assert.Equal(t, map[string]any{
		"type":        "string",
		"description": "mode",
		"enum":        []any{"fast", "slow"},
	}, tool.Definition.Params.Properties["mode"])

	result, err := tool.Run(t.Context(), json.RawMessage(`{"value":"hello"}`))
	require.NoError(t, err)
	assert.Equal(t, "hello", result.Content)
}

func TestPluginSetupDiagnosticsAndAtomicToolRegistration(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "missing", `return { id = "missing", api = 1 }`)
	writePlugin(t, root, "not-function", `return { id = "not-function", api = 1, setup = "no" }`)
	writePlugin(t, root, "partial", `
local M = { id = "partial", api = 1 }
M.setup = function(plugin)
  plugin.tool({name = "valid", description = "valid", input = plugin.schema.object({}), run = function() return "ok" end})
  plugin.tool({name = "invalid", description = "invalid", input = plugin.schema.string(), run = function() return "bad" end})
end
return M
`)
	writePlugin(t, root, "bad-opts", `
local M = { id = "bad-opts", api = 1 }
M.setup = function(plugin)
  plugin.tool({name = "bad-opts", description = "bad", input = {x = plugin.schema.string("d", {bogus = true})}, run = function() return "x" end})
end
return M
`)

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []discover.Package{
		{Name: "missing", Root: "missing"},
		{Name: "not-function", Root: "not-function"},
		{Name: "partial", Root: "partial"},
		{Name: "bad-opts", Root: "bad-opts"},
	})
	require.NoError(t, err)
	assert.Len(t, snapshot.Runtimes, 1)
	assert.Equal(t, "missing", snapshot.Runtimes[0].Metadata.ID)
	assert.Empty(t, snapshot.Tools())
	require.Len(t, snapshot.Diagnostics, 3)
	phases := map[string]string{}
	for _, diagnostic := range snapshot.Diagnostics {
		phases[diagnostic.PluginID] = diagnostic.Phase
	}
	assert.Equal(t, "setup", phases["not-function"])
	assert.Equal(t, "setup", phases["partial"])
	assert.Equal(t, "setup", phases["bad-opts"])
}

func TestPluginDuplicateToolsDiscardAllConflictingPlugins(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "one", pluginWithTool("one", "shared"))
	writePlugin(t, root, "two", pluginWithTool("two", "shared"))
	writePlugin(t, root, "three", pluginWithTool("three", "unique"))

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []discover.Package{
		{Name: "one", Root: "one"}, {Name: "two", Root: "two"}, {Name: "three", Root: "three"},
	})
	require.NoError(t, err)
	require.Len(t, snapshot.Runtimes, 1)
	require.Len(t, snapshot.Tools(), 1)
	assert.Equal(t, "three", snapshot.Runtimes[0].Metadata.ID)
	assert.Equal(t, "unique", snapshot.Tools()[0].Definition.Name)
	require.Len(t, snapshot.Diagnostics, 2)
	for _, diagnostic := range snapshot.Diagnostics {
		assert.Equal(t, "register", diagnostic.Phase)
		assert.Contains(t, diagnostic.Err.Error(), `duplicate tool name "shared"`)
	}
}

func TestPluginToolInputAndResults(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "handlers", `
local M = { id = "handlers", api = 1 }
M.setup = function(plugin)
  plugin.tool({name = "string", description = "string", input = plugin.schema.object({value = plugin.schema.string()}), run = function(input) return input.value end})
  plugin.tool({name = "table", description = "table", input = plugin.schema.object({}), run = function() return {content = "table result"} end})
  plugin.tool({name = "enum", description = "enum", input = plugin.schema.object({value = plugin.schema.enum({"a", "b"})}), run = function() return "ok" end})
  plugin.tool({name = "nested", description = "nested", input = plugin.schema.object({value = plugin.schema.object({items = plugin.schema.array(plugin.schema.integer())})}), run = function() return "ok" end})
  plugin.tool({name = "bad", description = "bad", input = plugin.schema.object({}), run = function() return 42 end})
  plugin.tool({name = "panic", description = "panic", input = plugin.schema.object({}), run = function() error("boom") end})
end
return M
`)
	snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: "handlers", Root: "handlers"}})
	require.NoError(t, err)
	tools := map[string]tooldef.Tool{}
	for _, tool := range snapshot.Tools() {
		tools[tool.Definition.Name] = tool
	}

	result, err := tools["string"].Run(t.Context(), json.RawMessage(`{"value":"ok"}`))
	require.NoError(t, err)
	assert.Equal(t, "ok", result.Content)
	result, err = tools["table"].Run(t.Context(), json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.Equal(t, "table result", result.Content)

	for name, input := range map[string]string{
		"missing":   `{}`,
		"primitive": `{"value":3}`,
		"enum":      `{"value":"other"}`,
		"nested":    `{"value":{"items":[1,"bad"]}}`,
	} {
		toolName := name
		if name == "missing" || name == "primitive" {
			toolName = "string"
		}
		if name == "enum" {
			toolName = "enum"
		}
		if name == "nested" {
			toolName = "nested"
		}
		_, err := tools[toolName].Run(t.Context(), json.RawMessage(input))
		assert.Error(t, err, name)
	}
	_, err = tools["bad"].Run(t.Context(), json.RawMessage(`{}`))
	assert.Error(t, err)
	_, err = tools["panic"].Run(t.Context(), json.RawMessage(`{}`))
	assert.Error(t, err)
}
