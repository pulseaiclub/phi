package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// runtimeContextKey namespaces context values set by the runtime tests.
type runtimeContextKey string

func TestPluginManagerLoadsMetadataAndKeepsPackagesIsolated(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "first", `
local M = { id = "first", api = 1, version = "1.0.0" }
M.setup = function(host) end
return M
`)
	writePlugin(t, root, "second", `
assert(pkg == nil and os == nil and io == nil and http == nil)
return { id = "second", api = 1 }
`)

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []Package{
		{Name: "first", Root: "first"},
		{Name: "second", Root: "second"},
	})
	require.NoError(t, err)
	require.Len(t, snapshot.Runtimes, 2)
	require.Empty(t, snapshot.Diagnostics)
	assert.Equal(t, Metadata{ID: "first", API: 1, Version: "1.0.0"}, snapshot.Runtimes[0].Metadata)
	assert.Equal(t, Metadata{ID: "second", API: 1}, snapshot.Runtimes[1].Metadata)
	assert.Equal(t, uint64(1), snapshot.Runtimes[0].Generation)

	require.NoError(t, manager.Close())
	require.NoError(t, manager.Close())
	assert.True(t, snapshot.Runtimes[0].Env.Closed())
	assert.True(t, snapshot.Runtimes[1].Env.Closed())
}

func TestPluginManagerIsolatesInvalidMetadata(t *testing.T) {
	root := t.TempDir()
	cases := map[string]string{
		"missing-id":  `return { api = 1 }`,
		"wrong-id":    `return { id = "other", api = 1 }`,
		"missing-api": `return { id = "missing-api" }`,
		"wrong-api":   `return { id = "wrong-api", api = 2 }`,
		"not-table":   `return "not a table"`,
	}
	packages := make([]Package, 0, len(cases))
	for name, entry := range cases {
		writePlugin(t, root, name, entry)
		packages = append(packages, Package{Name: name, Root: name})
	}

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), packages)
	require.NoError(t, err)
	assert.Empty(t, snapshot.Runtimes)
	require.Len(t, snapshot.Diagnostics, len(cases))
	for _, diagnostic := range snapshot.Diagnostics {
		assert.Equal(t, "load", diagnostic.Phase)
		assert.NotEmpty(t, diagnostic.PluginID)
		assert.Error(t, diagnostic.Err)
	}
}

func TestPluginManagerRejectsInvalidPackageList(t *testing.T) {
	manager := NewPluginManager(t.TempDir())
	for name, packages := range map[string][]Package{
		"duplicate":    {{Name: "same", Root: "a"}, {Name: "same", Root: "b"}},
		"missing name": {{Root: "a"}},
		"missing root": {{Name: "a"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := manager.Load(t.Context(), packages)
			require.Error(t, err)
		})
	}
}

func TestPluginManagerDoesNotLoadCancelledContext(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "cancelled", `error("must not load")`)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	snapshot, err := NewPluginManager(root).Load(ctx, []Package{{Name: "cancelled", Root: "cancelled"}})
	require.NoError(t, err)
	require.Len(t, snapshot.Diagnostics, 1)
	assert.Equal(t, "cancelled", snapshot.Diagnostics[0].PluginID)
	assert.ErrorIs(t, snapshot.Diagnostics[0].Err, context.Canceled)
	assert.Empty(t, snapshot.Runtimes)
}

func writePlugin(t *testing.T, root, name, entry string) {
	t.Helper()
	dir := filepath.Join(root, name, "src", name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "init.lua"), []byte(entry), 0o644))
}

func TestPluginToolsExposeSchemaAndInvoke(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "tools", `
local M = { id = "tools", api = 1 }
M.setup = function(host)
  host.tool({
    name = "echo", description = "echo value", readable = true,
    input = {
      value = host.schema.string("the value"),
      mode = host.schema.enum({"fast", "slow"}, "mode", {optional = true}),
    },
    run = function(input)
      return input.value
    end,
  })
end
return M
`)

	snapshot, err := NewPluginManager(root).Load(t.Context(), []Package{{Name: "tools", Root: "tools"}})
	require.NoError(t, err)
	require.Len(t, snapshot.Runtimes, 1)
	require.Len(t, snapshot.Tools, 1)
	require.Empty(t, snapshot.Diagnostics)
	tool := snapshot.Tools[0]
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
		"type":        "enum",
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
M.setup = function(host)
  host.tool({name = "valid", description = "valid", input = host.schema.object({}), run = function() return "ok" end})
  host.tool({name = "invalid", description = "invalid", input = host.schema.string(), run = function() return "bad" end})
end
return M
`)
	writePlugin(t, root, "bad-opts", `
local M = { id = "bad-opts", api = 1 }
M.setup = function(host)
  host.tool({name = "bad-opts", description = "bad", input = {x = host.schema.string("d", {bogus = true})}, run = function() return "x" end})
end
return M
`)

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []Package{
		{Name: "missing", Root: "missing"},
		{Name: "not-function", Root: "not-function"},
		{Name: "partial", Root: "partial"},
		{Name: "bad-opts", Root: "bad-opts"},
	})
	require.NoError(t, err)
	assert.Len(t, snapshot.Runtimes, 1)
	assert.Equal(t, "missing", snapshot.Runtimes[0].Metadata.ID)
	assert.Empty(t, snapshot.Tools)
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
	snapshot, err := manager.Load(t.Context(), []Package{
		{Name: "one", Root: "one"}, {Name: "two", Root: "two"}, {Name: "three", Root: "three"},
	})
	require.NoError(t, err)
	require.Len(t, snapshot.Runtimes, 1)
	require.Len(t, snapshot.Tools, 1)
	assert.Equal(t, "three", snapshot.Runtimes[0].Metadata.ID)
	assert.Equal(t, "unique", snapshot.Tools[0].Definition.Name)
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
M.setup = function(host)
  host.tool({name = "string", description = "string", input = host.schema.object({value = host.schema.string()}), run = function(input) return input.value end})
  host.tool({name = "table", description = "table", input = host.schema.object({}), run = function() return {content = "table result"} end})
  host.tool({name = "enum", description = "enum", input = host.schema.object({value = host.schema.enum({"a", "b"})}), run = function() return "ok" end})
  host.tool({name = "nested", description = "nested", input = host.schema.object({value = host.schema.object({items = host.schema.array(host.schema.integer())})}), run = function() return "ok" end})
  host.tool({name = "bad", description = "bad", input = host.schema.object({}), run = function() return 42 end})
  host.tool({name = "panic", description = "panic", input = host.schema.object({}), run = function() error("boom") end})
end
return M
`)
	snapshot, err := NewPluginManager(root).Load(t.Context(), []Package{{Name: "handlers", Root: "handlers"}})
	require.NoError(t, err)
	tools := map[string]tooldef.Tool{}
	for _, tool := range snapshot.Tools {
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

func TestPluginToolLifecycleContextCancellationAndClose(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "lifecycle", `
local M = { id = "lifecycle", api = 1, calls = 0 }
M.setup = function(host)
  host.tool({name = "count", description = "count", input = host.schema.object({}), run = function() M.calls = M.calls + 1; return tostring(M.calls) end})
  host.tool({name = "block", description = "block", input = host.schema.object({}), run = function() return block() end})
end
return M
`)
	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []Package{{Name: "lifecycle", Root: "lifecycle"}})
	require.NoError(t, err)
	tools := map[string]tooldef.Tool{}
	for _, tool := range snapshot.Tools {
		tools[tool.Definition.Name] = tool
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = tools["count"].Run(cancelled, json.RawMessage(`{}`))
	require.ErrorIs(t, err, context.Canceled)
	result, err := tools["count"].Run(t.Context(), json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.Equal(t, "1", result.Content)
	entered := make(chan struct{})
	release := make(chan struct{})
	lug.Bind(snapshot.Runtimes[0].Env, "block", func() (lug.Value, error) {
		close(entered)
		<-release
		return lug.String("done"), nil
	})
	handlerDone := make(chan error, 1)
	go func() {
		_, callErr := tools["block"].Run(t.Context(), json.RawMessage(`{}`))
		handlerDone <- callErr
	}()
	<-entered
	closeDone := make(chan error, 1)
	go func() { closeDone <- manager.Close() }()
	select {
	case <-closeDone:
		t.Fatal("Close returned while callback was running")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-closeDone)
	assert.NoError(t, <-handlerDone)
	_, err = tools["count"].Run(t.Context(), json.RawMessage(`{}`))
	assert.Error(t, err)
}

func TestPluginToolCallsAreSerializedAndRestoreContext(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "serial", `
local M = { id = "serial", api = 1, active = 0 }
M.setup = function(host)
  host.tool({name = "serial", description = "serial", input = host.schema.object({}), run = function()
    M.active = M.active + 1
    if M.active > 1 then error("concurrent Lua callback") end
    for i = 1, 1000000 do end
    M.active = M.active - 1
    return "ok"
  end})
end
return M
`)
	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []Package{{Name: "serial", Root: "serial"}})
	require.NoError(t, err)
	tool := snapshot.Tools[0]
	original := context.WithValue(t.Context(), runtimeContextKey("restore"), "original")
	snapshot.Runtimes[0].Env.SetContext(original)
	ctx := context.WithValue(t.Context(), runtimeContextKey("restore"), "call")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, callErr := tool.Run(ctx, json.RawMessage(`{}`))
			errs <- callErr
		})
	}
	wg.Wait()
	close(errs)
	for callErr := range errs {
		assert.NoError(t, callErr)
	}
	assert.Equal(t, original, snapshot.Runtimes[0].Env.Context())
	assert.NoError(t, manager.Close())
}

// Regression guard: example plugins must stay valid Lua 5.4 and load through
// the real manager, not just parse in an editor.
func TestExamplePluginsLoad(t *testing.T) {
	examples := filepath.Join("..", "..", "examples", "plugins")
	entries, err := os.ReadDir(examples)
	require.NoError(t, err)
	packages := make([]Package, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			packages = append(packages, Package{Name: entry.Name(), Root: entry.Name()})
		}
	}
	require.NotEmpty(t, packages)

	manager := NewPluginManager(examples)
	snapshot, err := manager.Load(t.Context(), packages)
	require.NoError(t, err)
	assert.Empty(t, snapshot.Diagnostics)
	require.Len(t, snapshot.Tools, 1)
	tool := snapshot.Tools[0]
	require.Equal(t, "hello", tool.Definition.Name)
	result, err := tool.Run(t.Context(), json.RawMessage(`{"name":"world"}`))
	require.NoError(t, err)
	assert.Equal(t, "Hello, world!", result.Content)
	result, err = tool.Run(t.Context(), json.RawMessage(`{"name":"world","punctuation":"?"}`))
	require.NoError(t, err)
	assert.Equal(t, "Hello, world?", result.Content)

	require.NoError(t, manager.Close())
}

func pluginWithTool(pluginID, toolName string) string {
	entry := `local M = { id = "PLUGIN", api = 1 }
M.setup = function(host)
  host.tool({name = "NAME", description = "tool", input = host.schema.object({}), run = function() return "ok" end})
end
return M
`
	entry = strings.ReplaceAll(entry, "PLUGIN", strings.TrimSpace(pluginID))
	return strings.ReplaceAll(entry, "NAME", toolName)
}
