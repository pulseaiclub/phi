package extension_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/extension"
	ext "github.com/pulseaiclub/phi/internal/extension/api"
)

func TestLoadModelAndStream(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "echo")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: echo\nentry: index.lua\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.lua"), []byte(`
		phi.register_model{name = "direct", base_url = "https://example.test", context_window = 42}
		phi.register_model{
			name = "echo",
			context_window = 1000,
			stream = function(request, emit)
				emit{content = request.messages[1].content, usage = {total_tokens = 2}}
			end,
		}
	`), 0o600))
	runner, warnings, err := extension.Load(root, "")
	require.NoError(t, err)
	require.Empty(t, warnings)
	t.Cleanup(runner.Close)
	require.Len(t, runner.ExtensionModels(), 2)

	route, ok := runner.LookupModel("echo")
	require.True(t, ok)
	assert.Equal(t, "echo", route.Ext)
	messages, _ := json.Marshal([]map[string]string{{"content": "hello"}})
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{Model: "echo", MessagesJSON: messages})
	require.NoError(t, err)
	var events []ext.ModelStreamEvent
	for event, err := range stream {
		require.NoError(t, err)
		events = append(events, event)
	}
	require.Len(t, events, 2)
	assert.Equal(t, "hello", events[0].Content)
	assert.Equal(t, "done", events[1].Type)
}

func TestFailedReloadKeepsPreviousModel(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "echo")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: echo\nentry: index.lua\n"), 0o600))
	entry := filepath.Join(dir, "index.lua")
	require.NoError(t, os.WriteFile(entry, []byte(`
		phi.register_model{
			name = "echo",
			stream = function(request, emit) emit{content = "old"} end,
		}
	`), 0o600))
	runner, warnings, err := extension.Load(root, "")
	require.NoError(t, err)
	require.Empty(t, warnings)
	t.Cleanup(runner.Close)
	require.NoError(t, os.WriteFile(entry, []byte(`phi.register_model{`), 0o600))
	require.Error(t, runner.ReloadExtension("echo"))
	route, ok := runner.LookupModel("echo")
	require.True(t, ok)
	stream, err := runner.ModelStream(t.Context(), route, ext.ModelInvoke{Model: "echo"})
	require.NoError(t, err)
	for event, err := range stream {
		require.NoError(t, err)
		if event.Content != "" {
			assert.Equal(t, "old", event.Content)
		}
	}
}

func TestLoadRejectsLegacyManifest(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "legacy")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: legacy\nexec: ./legacy\n"), 0o600))
	runner, warnings, err := extension.Load(root, "")
	require.NoError(t, err)
	t.Cleanup(runner.Close)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Message, "entry is required")
	assert.Empty(t, runner.Loaded())
}
