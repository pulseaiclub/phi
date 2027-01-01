package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cli "github.com/pulseaiclub/pli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/plugin/loader"
)

func TestPluginList(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(workspace)
	require.NoError(t, os.Mkdir(".git", 0o755))

	var out strings.Builder
	require.NoError(t, listPlugins(&out))
	assert.Equal(t, "(no plugins found)\n", out.String())
	assert.NoDirExists(t, filepath.Join(home, ".phi"))

	cwd, err := os.Getwd()
	require.NoError(t, err)
	projectRoot := filepath.Join(cwd, ".phi", "plugins")
	userRoot := filepath.Join(home, ".phi", "plugins")
	makePlugin := func(root, name string) string {
		t.Helper()
		dir := filepath.Join(root, name)
		entry := filepath.Join(dir, "src", name, "init.lua")
		require.NoError(t, os.MkdirAll(filepath.Dir(entry), 0o755))
		require.NoError(t, os.WriteFile(entry, []byte(`error("must not run")`), 0o644))
		return dir
	}
	projectPlugin := makePlugin(projectRoot, "local")
	userPlugin := makePlugin(userRoot, "shared")
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "sdk", "src"), 0o755))
	out.Reset()
	require.NoError(t, listPlugins(&out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 3)
	assert.Equal(t, []string{"NAME", "PATH", "STATUS", "SOURCE", "COMMIT"}, strings.Fields(lines[0]))
	assert.Equal(t, []string{"local", projectPlugin, "manual", "-", "-"}, strings.Fields(lines[1]))
	assert.Equal(t, []string{"shared", userPlugin, "manual", "-", "-"}, strings.Fields(lines[2]))

	customPlugin := makePlugin(filepath.Join(home, "custom"), "other")
	require.NoError(t, os.WriteFile(filepath.Join(home, ".phi", "config.yaml"), []byte("plugins: [~/custom]\n"), 0o644))
	out.Reset()
	require.NoError(t, listPlugins(&out))
	lines = strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	assert.Equal(t, []string{"other", customPlugin, "manual", "-", "-"}, strings.Fields(lines[1]))
}

func TestPluginInstallAndRemove(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(workspace)
	require.NoError(t, os.Mkdir(".git", 0o755))
	const id = "my-plugin"
	source := filepath.Join(workspace, "local-source")
	entry := filepath.Join(source, "src", id, "init.lua")
	require.NoError(t, os.MkdirAll(filepath.Dir(entry), 0o755))
	require.NoError(t, os.WriteFile(entry, []byte(`return { id = "my-plugin", api = 1, version = "1.0.0" }`), 0o644))

	args := []string{"plugin", "install", "./local-source"}
	require.NoError(t, root().Dispatch(args))
	phiHome := filepath.Join(home, ".phi")
	userRoot := filepath.Join(phiHome, "plugins")
	entries, err := os.ReadDir(phiHome)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "plugins", entries[0].Name())
	assert.NoDirExists(t, filepath.Join(workspace, ".phi"))
	packages, err := discover.Discover(userRoot)
	require.NoError(t, err)
	require.Equal(t, []discover.Package{{Name: id, Root: id}}, packages)

	canonicalSource, err := filepath.EvalSymlinks(source)
	require.NoError(t, err)
	var out strings.Builder
	require.NoError(t, listPlugins(&out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	assert.Equal(
		t,
		[]string{id, filepath.Join(userRoot, id), "managed", canonicalSource, "-"},
		strings.Fields(lines[1]),
	)
	require.ErrorContains(t, root().Dispatch(args), "already exists")

	configPath := filepath.Join(phiHome, "config.yaml")
	config := []byte("# Do not rewrite this\nplugins: [~/custom]\n")
	require.NoError(t, os.WriteFile(configPath, config, 0o644))
	err = root().Dispatch(args)
	require.ErrorContains(t, err, "exclude")
	assert.ErrorContains(t, err, "add it to the plugins list")
	require.NoError(t, root().Dispatch([]string{"plugin", "remove", id}))
	assert.NoDirExists(t, filepath.Join(userRoot, id))
	assert.NoDirExists(t, filepath.Join(home, "custom"))
	assert.FileExists(t, entry)
	data, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, config, data)
}

func TestPluginRemoveRefusesManualPlugin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	entry := filepath.Join(home, ".phi", "plugins", "manual", "src", "manual", "init.lua")
	require.NoError(t, os.MkdirAll(filepath.Dir(entry), 0o755))
	require.NoError(t, os.WriteFile(entry, []byte("return {}\n"), 0o644))

	require.ErrorContains(t, root().Dispatch([]string{"plugin", "remove", "manual"}), "not managed")
	assert.FileExists(t, entry)
}

func TestPluginInstallAndRemoveUsage(t *testing.T) {
	for _, args := range [][]string{
		{"plugin", "install"},
		{"plugin", "install", "one", "two"},
		{"plugin", "install", "one", "--ref", "main"},
		{"plugin", "remove"},
		{"plugin", "remove", "one", "two"},
	} {
		var usage *cli.UsageError
		require.ErrorAs(t, root().Dispatch(args), &usage)
	}
}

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
