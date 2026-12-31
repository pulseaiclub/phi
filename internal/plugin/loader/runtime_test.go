package loader

import (
	"context"
	"encoding/json"
	"os"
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
