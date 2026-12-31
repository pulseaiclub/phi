package loader

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

func TestPluginManagerLoadsMetadataAndKeepsPackagesIsolated(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "first", `
local M = { id = "first", api = 1, version = "1.0.0" }
M.setup = function(plugin) end
return M
`)
	writePlugin(t, root, "second", `
assert(type(math) == "table" and type(os) == "table" and type(io) == "table" and type(http) == "table")
assert(type(string) == "table" and type(table) == "table" and type(coroutine) == "table")
assert(type(json) == "table" and type(package) == "table" and type(pkg) == "table")
assert(type(base64) == "table" and type(url) == "table" and type(utf8) == "table")
assert(type(crypto) == "table" and type(hex) == "table" and type(time) == "table" and type(debug) == "table")
assert(type(require) == "function" and type(load) == "function" and type(loadfile) == "function")
return { id = "second", api = 1 }
`)

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []discover.Package{
		{Name: "first", Root: "first"},
		{Name: "second", Root: "second"},
	})
	require.NoError(t, err)
	require.Len(t, snapshot.Runtimes, 2)
	require.Empty(t, snapshot.Diagnostics)
	assert.Equal(t, pluginruntime.Metadata{ID: "first", API: 1, Version: "1.0.0"}, snapshot.Runtimes[0].Metadata)
	assert.Equal(t, pluginruntime.Metadata{ID: "second", API: 1}, snapshot.Runtimes[1].Metadata)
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
	packages := make([]discover.Package, 0, len(cases))
	for name, entry := range cases {
		writePlugin(t, root, name, entry)
		packages = append(packages, discover.Package{Name: name, Root: name})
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
	for name, packages := range map[string][]discover.Package{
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

	snapshot, err := NewPluginManager(root).Load(ctx, []discover.Package{{Name: "cancelled", Root: "cancelled"}})
	require.NoError(t, err)
	require.Len(t, snapshot.Diagnostics, 1)
	assert.Equal(t, "cancelled", snapshot.Diagnostics[0].PluginID)
	assert.ErrorIs(t, snapshot.Diagnostics[0].Err, context.Canceled)
	assert.Empty(t, snapshot.Runtimes)
}
