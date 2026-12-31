package loader

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/plugin/discover"
	"github.com/pulseaiclub/phi/internal/plugin/kinds"
)

func TestPluginModelRegistersProviderAndModels(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "local-llm", `
local M = { id = "local-llm", api = 1 }
M.setup = function(plugin)
  plugin.model({
    id = "local-llm",
    api = "OpenAI",
    base_url = "http://localhost:11434/v1",
    models = {
      { id = "qwen3-coder", context_window = 262144, max_tokens = 8192 },
      { id = "vision", context_window = 131072, max_tokens = 8192, image_enabled = true },
    },
  })
  plugin.model({
    id = "cloud",
    api = "Anthropic",
    base_url = "https://relay.example.com",
    models = { { id = "sonnet", context_window = 200000, max_tokens = 64000 } },
  })
end
return M
`)

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []discover.Package{{Name: "local-llm", Root: "local-llm"}})
	require.NoError(t, err)
	assert.Empty(t, snapshot.Diagnostics)
	require.Len(t, snapshot.Models(), 2)

	assert.Equal(t, kinds.ModelProvider{
		ID:      "local-llm",
		API:     core.OpenAI,
		BaseURL: "http://localhost:11434/v1",
		Models: []kinds.ModelSpec{
			{ID: "qwen3-coder", ContextWindow: 262144, MaxTokens: 8192},
			{ID: "vision", ContextWindow: 131072, MaxTokens: 8192, ImageEnabled: true},
		},
	}, snapshot.Models()[0])
	assert.Equal(t, "cloud", snapshot.Models()[1].ID)
	assert.Equal(t, core.Anthropic, snapshot.Models()[1].API)

	require.NoError(t, manager.Close())
}

func TestModelProviderConfigs(t *testing.T) {
	provider := kinds.ModelProvider{
		ID:      "ollama",
		API:     core.OpenAI,
		BaseURL: "http://localhost:11434/v1",
		Models: []kinds.ModelSpec{
			{ID: "qwen3-coder", ContextWindow: 262144, MaxTokens: 8192},
			{ID: "vision", ContextWindow: 131072, MaxTokens: 8192, ImageEnabled: true},
		},
	}
	assert.Equal(t, []core.ModelConfig{
		{
			Name: "ollama/qwen3-coder", BaseURL: "http://localhost:11434/v1",
			API: core.OpenAI, ContextWindow: 262144, MaxTokens: 8192,
		},
		{
			Name: "ollama/vision", BaseURL: "http://localhost:11434/v1",
			API: core.OpenAI, ContextWindow: 131072, MaxTokens: 8192, ImageEnabled: true,
		},
	}, provider.Configs())
}

func TestPluginModelRejectsInvalidProviders(t *testing.T) {
	cases := map[string]string{
		"bad-api": `
local M = { id = "bad-api", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "bad-api", api = "grpc", base_url = "http://x.example", models = {{id = "m", context_window = 100, max_tokens = 10}}})
end
return M
`,
		"bad-url": `
local M = { id = "bad-url", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "bad-url", api = "OpenAI", base_url = "not a url", models = {{id = "m", context_window = 100, max_tokens = 10}}})
end
return M
`,
		"tokens-over-window": `
local M = { id = "tokens-over-window", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "tokens-over-window", api = "OpenAI", base_url = "http://x.example", models = {{id = "m", context_window = 100, max_tokens = 200}}})
end
return M
`,
		"duplicate-model": `
local M = { id = "duplicate-model", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "duplicate-model", api = "OpenAI", base_url = "http://x.example", models = {
    {id = "m", context_window = 100, max_tokens = 10},
    {id = "m", context_window = 100, max_tokens = 10},
  }})
end
return M
`,
		"unknown-model-field": `
local M = { id = "unknown-model-field", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "unknown-model-field", api = "OpenAI", base_url = "http://x.example", models = {{id = "m", context_window = 100, max_tokens = 10, endpoint = "x"}}})
end
return M
`,
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writePlugin(t, root, name, entry)
			snapshot, err := NewPluginManager(root).Load(t.Context(), []discover.Package{{Name: name, Root: name}})
			require.NoError(t, err)
			assert.Empty(t, snapshot.Models())
			require.Len(t, snapshot.Diagnostics, 1)
			assert.Equal(t, "setup", snapshot.Diagnostics[0].Phase)
			assert.Equal(t, name, snapshot.Diagnostics[0].PluginID)
		})
	}
}

func TestPluginModelDuplicateProvidersDiscardPlugins(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "one", `
local M = { id = "one", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "shared", api = "OpenAI", base_url = "http://one.example", models = {{id = "m", context_window = 100, max_tokens = 10}}})
end
return M
`)
	writePlugin(t, root, "two", `
local M = { id = "two", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "shared", api = "Gemini", base_url = "http://two.example", models = {{id = "m", context_window = 100, max_tokens = 10}}})
end
return M
`)
	writePlugin(t, root, "three", `
local M = { id = "three", api = 1 }
M.setup = function(plugin)
  plugin.model({id = "unique", api = "OpenAI", base_url = "http://three.example", models = {{id = "m", context_window = 100, max_tokens = 10}}})
end
return M
`)

	manager := NewPluginManager(root)
	snapshot, err := manager.Load(t.Context(), []discover.Package{
		{Name: "one", Root: "one"}, {Name: "two", Root: "two"}, {Name: "three", Root: "three"},
	})
	require.NoError(t, err)
	require.Len(t, snapshot.Models(), 1)
	assert.Equal(t, "unique", snapshot.Models()[0].ID)
	require.Len(t, snapshot.Diagnostics, 2)
	assert.Len(t, snapshot.Runtimes, 1)
	assert.Equal(t, "three", snapshot.Runtimes[0].Metadata.ID)
	for _, diagnostic := range snapshot.Diagnostics {
		assert.Equal(t, "register", diagnostic.Phase)
		assert.Contains(t, diagnostic.Err.Error(), `duplicate provider id "shared"`)
	}
	require.NoError(t, manager.Close())
}
