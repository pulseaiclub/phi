package loader

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func TestExplicitPackageCanLoadNoncanonicalEntry(t *testing.T) {
	root := t.TempDir()
	packageDir := filepath.Join(root, "example", "src")
	require.NoError(t, os.MkdirAll(packageDir, 0o755))
	source := []byte(`return { id = "example", api = 1 }`)
	require.NoError(t, os.WriteFile(filepath.Join(packageDir, "example.lua"), source, 0o644))
	manager := NewPluginManager(root)
	t.Cleanup(func() { assert.NoError(t, manager.Close()) })

	snapshot, err := manager.Load(t.Context(), []discover.Package{{Name: "example", Root: "example"}})
	require.NoError(t, err)
	require.Empty(t, snapshot.Diagnostics)
	require.Len(t, snapshot.Runtimes, 1)
	assert.Equal(t, "example", snapshot.Runtimes[0].Metadata.ID)
}

func TestPluginDependenciesStayWithInstallation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	writeDependencyVersions(t, repo)
	workspace := t.TempDir()
	subdir := filepath.Join(workspace, "subdir")
	plugins := filepath.Join(workspace, ".phi", "plugins")
	require.NoError(t, os.MkdirAll(subdir, 0o755))
	for name, version := range map[string]string{"first": "1.0-1", "second": "2.0-1"} {
		writePlugin(t, plugins, name, fmt.Sprintf(`
assert(pkg.root() == %q)
local ok, err = pcall(pkg.root, %q)
assert(not ok and string.find(err, "fixed by the host", 1, true))
assert(pkg.root() == %q)
pkg.add{ url = %q, tag = %q }
return { id = %q, api = 1, version = require("marker") }
`, filepath.Join(plugins, name, ".lug"), filepath.Join(workspace, "redirected"),
			filepath.Join(plugins, name, ".lug"), repo, "v"+version, name))
	}

	locks := map[string][]byte{}
	legacyRoots := []string{filepath.Join(workspace, ".lug"), filepath.Join(plugins, ".lug")}
	for i, dir := range []string{workspace, subdir} {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Chdir(dir)
			pluginRoot := filepath.Join(".phi", "plugins")
			if i != 0 {
				pluginRoot = filepath.Join("..", pluginRoot)
			}
			packages, err := discover.Discover(pluginRoot)
			require.NoError(t, err)
			manager := NewPluginManager(pluginRoot)
			t.Cleanup(func() { assert.NoError(t, manager.Close()) })
			snapshot, err := manager.Load(t.Context(), packages)
			require.NoError(t, err)
			require.Empty(t, snapshot.Diagnostics)
			require.Len(t, snapshot.Runtimes, 2)
			assert.Equal(t, "1.0-1", snapshot.Runtimes[0].Metadata.Version)
			assert.Equal(t, "2.0-1", snapshot.Runtimes[1].Metadata.Version)
			for _, name := range []string{"first", "second"} {
				lock, err := os.ReadFile(filepath.Join(plugins, name, ".lug", "lug.lock"))
				require.NoError(t, err)
				if i == 0 {
					locks[name] = lock
				} else {
					assert.Equal(t, locks[name], lock)
				}
			}
			assert.NoDirExists(t, filepath.Join(dir, ".lug"))
			for _, root := range legacyRoots {
				if i == 0 {
					assert.NoDirExists(t, root)
				} else {
					contents, err := os.ReadFile(filepath.Join(root, "lug.lock"))
					require.NoError(t, err)
					assert.Equal(t, "legacy lock", string(contents))
				}
			}
			assert.NoDirExists(t, filepath.Join(workspace, "redirected"))
		})
		if i == 0 {
			for _, root := range legacyRoots {
				require.NoError(t, os.Mkdir(root, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, "lug.lock"), []byte("legacy lock"), 0o600))
			}
			// The next load must reuse the installed dependencies without cloning.
			require.NoError(t, os.Rename(filepath.Join(repo, ".git"), filepath.Join(repo, "offline")))
		}
	}
}

func writeDependencyVersions(t *testing.T, repo string) {
	t.Helper()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%v: %s", args, out)
	}
	git("init", "--template=")
	for _, version := range []string{"1.0-1", "2.0-1"} {
		rockspec := fmt.Sprintf(`package = "marker"
version = %q
dependencies = { "lug >= 0.1" }
build = { type = "builtin", modules = { marker = "marker.lua" } }
`, version)
		require.NoError(t, os.WriteFile(filepath.Join(repo, "rockspec"), []byte(rockspec), 0o600))
		module := fmt.Sprintf("return %q\n", version)
		require.NoError(t, os.WriteFile(filepath.Join(repo, "marker.lua"), []byte(module), 0o600))
		git("add", ".")
		git(
			"-c",
			"user.name=Plugin Test",
			"-c",
			"user.email=test@example.com",
			"commit",
			"--no-gpg-sign",
			"-m",
			version,
		)
		git("tag", "--no-sign", "v"+version)
	}
}

func TestPluginToolLifecycleContextCancellationAndClose(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "lifecycle", `
local M = { id = "lifecycle", api = 1, calls = 0 }
M.setup = function(plugin)
  plugin.tool({name = "count", description = "count", input = plugin.schema.object({}), run = function() M.calls = M.calls + 1; return tostring(M.calls) end})
  plugin.tool({name = "block", description = "block", input = plugin.schema.object({}), run = function() return block() end})
end
return M
`)
	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []discover.Package{{Name: "lifecycle", Root: "lifecycle"}})
	require.NoError(t, err)
	tools := map[string]tooldef.Tool{}
	for _, tool := range snapshot.Tools() {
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
M.setup = function(plugin)
  plugin.tool({name = "serial", description = "serial", input = plugin.schema.object({}), run = function()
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
	snapshot, err := manager.Load(t.Context(), []discover.Package{{Name: "serial", Root: "serial"}})
	require.NoError(t, err)
	tool := snapshot.Tools()[0]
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
