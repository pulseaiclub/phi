package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/project/model"
)

// Registered names use a prov/ prefix no other test touches, so the global
// registry cannot leak into unrelated lookups.
func TestAllModelsAppendsPluginRegistrations(t *testing.T) {
	cfg := &Config{
		Models: []core.ModelConfig{
			{Name: "main", API: core.OpenAI, APIKey: "k", BaseURL: "https://api.example/v1"},
			// Same name as the plugin model: config wins, e.g. to add a key.
			{Name: "prov/vision", API: core.Anthropic, APIKey: "override"},
		},
		SkillPaths: []string{"skills"},
	}
	t.Cleanup(model.ResetModels)
	require.NoError(t, model.RegisterModels([]core.ModelConfig{
		{Name: "prov/local", BaseURL: "http://127.0.0.1:11434/v1", API: core.OpenAI, ContextWindow: 1000},
		{Name: "prov/vision", BaseURL: "http://127.0.0.1:11434/v1", API: core.OpenAI, ContextWindow: 500},
	}))

	models := cfg.AllModels()
	require.Len(t, models, 3)
	assert.Equal(t, "main", models[0].Name)
	assert.Equal(t, "prov/vision", models[1].Name)
	assert.Equal(t, core.Anthropic, models[1].API)
	assert.Equal(t, "prov/local", models[2].Name)
	assert.Equal(t, []string{"skills"}, models[2].SkillPaths)

	found, ok := cfg.FindModel("prov/local")
	require.True(t, ok)
	assert.Equal(t, "http://127.0.0.1:11434/v1", found.BaseURL)
}

func TestResolvePluginRoots(t *testing.T) {
	// No project context (empty cwd): only the user-level root, and a missing
	// root is harmless (Discover loads nothing from it).
	global := GlobalLayout{root: "/nonexistent-home"}
	assert.Equal(t,
		[]string{filepath.Join("/nonexistent-home", "plugins")},
		resolvePluginRoots(global, nil, ""),
	)

	// Project .phi/plugins from cwd up to the git root come first, so a
	// project overrides the user-level plugin of the same name.
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	nested := filepath.Join(repo, "a", "b")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "plugins"), 0o755))
	global = GlobalLayout{root: home}
	assert.Equal(t,
		[]string{
			filepath.Join(nested, ".phi", "plugins"),
			filepath.Join(repo, "a", ".phi", "plugins"),
			filepath.Join(repo, ".phi", "plugins"),
			filepath.Join(home, "plugins"),
		},
		resolvePluginRoots(global, nil, nested),
	)

	// Outside a repository the walk ends at the filesystem root; the global
	// root is also an ancestor .phi/plugins, so dedupe lists it exactly once.
	deep := filepath.Join(home, "x", "y")
	require.NoError(t, os.MkdirAll(deep, 0o755))
	roots := resolvePluginRoots(global, nil, deep)
	require.NotEmpty(t, roots)
	globalDir := filepath.Join(home, "plugins")
	count := 0
	for _, root := range roots {
		if root == globalDir {
			count++
		}
	}
	assert.Equal(t, 1, count, "dedupe keeps the global root once when it is also an ancestor")

	// Explicit roots expand ~ and drop blanks, replacing discovery entirely —
	// the project and user-level directories are not added.
	assert.Equal(t,
		[]string{expandHome("~/custom-plugins"), "/abs/root"},
		resolvePluginRoots(global, []string{"~/custom-plugins", " ", "", "/abs/root"}, nested),
	)
}
