package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/plugin/loader"
)

func TestPluginInitCreatesLoadablePackage(t *testing.T) {
	pluginsRoot := t.TempDir()
	const name = "my-plugin"
	dir := filepath.Join(pluginsRoot, name)
	shadow := filepath.Join(dir, "src", name+".lua")
	require.NoError(t, os.MkdirAll(filepath.Dir(shadow), 0o755))
	require.NoError(t, os.WriteFile(shadow, []byte(`error("not the plugin entry")`), 0o644))
	t.Chdir(dir)

	require.NoError(t, root().Dispatch([]string{"plugin", "init"}))
	packages, err := discover.Discover(pluginsRoot)
	require.NoError(t, err)
	require.Len(t, packages, 1)
	manager := loader.NewPluginManager(pluginsRoot)
	t.Cleanup(func() { assert.NoError(t, manager.Close()) })
	snapshot, err := manager.Load(t.Context(), packages)
	require.NoError(t, err)
	require.Empty(t, snapshot.Diagnostics)
	require.Len(t, snapshot.Runtimes, 1)
	assert.Equal(t, name, snapshot.Runtimes[0].Metadata.ID)
	tools := snapshot.Tools()
	require.Len(t, tools, 1)
	assert.Equal(t, "my-plugin_echo", tools[0].Definition.Name)
	result, err := tools[0].Run(t.Context(), json.RawMessage(`{"text":"hello"}`))
	require.NoError(t, err)
	assert.Equal(t, "hello", result.Content)
}

func TestPluginInitPreservesExistingEntry(t *testing.T) {
	const name = "my-plugin"
	dir := filepath.Join(t.TempDir(), name)
	entry := filepath.Join(dir, "src", name, "init.lua")
	require.NoError(t, os.MkdirAll(filepath.Dir(entry), 0o755))
	original := []byte("-- My plugin\n")
	require.NoError(t, os.WriteFile(entry, original, 0o644))
	t.Chdir(dir)

	err := root().Dispatch([]string{"plugin", "init"})
	require.ErrorContains(t, err, "already exists")
	data, err := os.ReadFile(entry)
	require.NoError(t, err)
	assert.Equal(t, original, data)
}

func TestPluginInitRejectsInvalidDirectoryName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my plugin")
	require.NoError(t, os.Mkdir(dir, 0o755))
	t.Chdir(dir)

	err := root().Dispatch([]string{"plugin", "init"})
	require.ErrorContains(t, err, "invalid plugin directory name")
	assert.NoDirExists(t, filepath.Join(dir, "src"))
}

func TestPluginInitRejectsSourceLinkOutsideDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-plugin")
	outside := t.TempDir()
	require.NoError(t, os.Mkdir(dir, 0o755))
	if err := os.Symlink(outside, filepath.Join(dir, "src")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	t.Chdir(dir)

	require.Error(t, root().Dispatch([]string{"plugin", "init"}))
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
}
