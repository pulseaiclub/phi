package project

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
)

// discoverInTempHome runs Discover("") with HOME redirected to a temp dir so
// tests never touch the real ~/.phi.
func discoverInTempHome(t *testing.T) *Project {
	t.Helper()
	home := t.TempDir()
	// os.UserHomeDir uses HOME on Unix and USERPROFILE on Windows.
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p, err := Discover("")
	require.NoError(t, err)
	return p
}

func TestDiscoverCreatesGlobalDirs(t *testing.T) {
	p := discoverInTempHome(t)

	for _, dir := range []string{
		p.Global().Root(),
		p.Global().BinDir(),
		p.Global().SkillsDir(),
		p.Global().ExtensionsDir(),
		p.Global().SessionBase(),
		p.Global().JobsDir(),
	} {
		info, err := os.Stat(dir)
		assert.NoErrorf(t, err, "expected dir %q to exist", dir)
		if err == nil {
			assert.Truef(t, info.IsDir(), "expected %q to be a directory", dir)
		}
	}
}

func TestExtensionsDirPath(t *testing.T) {
	p := discoverInTempHome(t)
	assert.Equal(t, filepath.Join(p.Global().Root(), "extensions"), p.Global().ExtensionsDir())
}

func TestLookBinPrefersBinDir(t *testing.T) {
	p := discoverInTempHome(t)
	fake := filepath.Join(p.Global().BinDir(), "rg")
	require.NoError(t, os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755))

	got, err := p.Global().LookBin("rg")
	require.NoError(t, err)
	assert.Equal(t, fake, got)
}

func TestLookBinFindsWindowsExe(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows binaries are installed with an .exe suffix")
	}
	p := discoverInTempHome(t)
	exe := filepath.Join(p.Global().BinDir(), "fd.exe")
	require.NoError(t, os.WriteFile(exe, []byte("MZ"), 0o755))

	got, err := p.Global().LookBin("fd")
	require.NoError(t, err)
	assert.Equal(t, exe, got)
}

func TestLookBinFallsBackToPATH(t *testing.T) {
	p := discoverInTempHome(t)
	got, err := p.Global().LookBin("sh")
	if err != nil {
		t.Skip(err.Error())
	}
	require.NotEmpty(t, got)
	assert.NotContains(t, got, p.Global().BinDir())
}

func TestProjectDirs(t *testing.T) {
	p := discoverInTempHome(t)
	assert.Equal(t, filepath.Join(p.Root(), ".phi", "extensions"), p.ExtensionsDir())
	assert.Equal(t, filepath.Join(p.Root(), ".phi", "mcp.json"), p.MCPConfigFile())
	assert.Equal(t, filepath.Join(p.Global().Root(), "shots.md"), p.Global().ShotsFile())
	assert.Equal(t, filepath.Join(p.Root(), ".phi", "shots.md"), p.ShotsFile())
}

func TestLoadConfigDefaults(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: deepseek-chat
    api_key: sk-test
`), 0o644))

	require.NoError(t, p.LoadConfig())
	cfg := p.Config()

	assert.Equal(t, "deepseek-chat", cfg.Model().Name)
	assert.Equal(t, "sk-test", cfg.Model().APIKey)
	assert.Equal(t, "https://api.openai.com/v1", cfg.Model().BaseURL)
	assert.Equal(t, p.Global().SkillsDir(), cfg.SkillPath)
	assert.True(t, cfg.Agents.Enabled) // default on when agents: absent
	// SkillPaths starts at the configured root; ~/.agents/skills follows.
	require.NotEmpty(t, cfg.SkillPaths)
	assert.Equal(t, p.Global().SkillsDir(), cfg.SkillPaths[0])
	// Model() carries the roots for agent.NewEngine.
	assert.Equal(t, cfg.SkillPaths, cfg.Model().SkillPaths)
}

// The theme key is optional: absent means the default, aliases canonicalize,
// and a typo is refused instead of quietly loading another palette.
func TestLoadConfigTheme(t *testing.T) {
	for _, tc := range []struct {
		name, theme, want string
		wantErr           string
	}{
		{name: "absent", theme: "", want: components.DefaultThemeName()},
		{name: "display name", theme: "theme: Darcula\n", want: "Darcula"},
		{name: "alias in any case", theme: "theme: SAKURA\n", want: "Pink"},
		{name: "unknown", theme: "theme: neon\n", wantErr: `theme: unknown theme "neon"; use one of: dark, darcula, pink, terminal`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := discoverInTempHome(t)
			config := "models:\n  - name: m\n    api_key: k\n" + tc.theme
			require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(config), 0o644))

			err := p.LoadConfig()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, p.Config().ThemeName)
			th, ok := components.ThemeByName(tc.want)
			require.True(t, ok)
			assert.Equal(t, th, p.Config().Theme())
		})
	}
}

func TestLoadConfigEnvOverrides(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: file-model
    api_key: file-key
skill_path: /from/file
`), 0o644))

	t.Setenv("PHI_MODEL", "env-model")
	t.Setenv("PHI_API_KEY", "env-key")
	t.Setenv("PHI_BASE_URL", "https://env.example/v1")
	t.Setenv("PHI_SKILL_PATH", "/from/env")

	require.NoError(t, p.LoadConfig())
	cfg := p.Config()
	// resolveSkillPaths cleans every root, so compare against the cleaned form.
	assert.Equal(t, filepath.FromSlash("/from/env"), cfg.SkillPaths[0], "the env path is the highest-priority root")
	assert.Equal(t, "file-model", cfg.Model().Name, "configured model takes precedence over PHI_MODEL")
	assert.Equal(t, "env-key", cfg.Model().APIKey)
	assert.Equal(t, "https://env.example/v1", cfg.Model().BaseURL)
	assert.Equal(t, "/from/env", cfg.SkillPath)
}

// TestSkillRootsOrder pins the root order and the ~ expansion: the configured
// directory first, then ~/.agents/skills, then .agents/skills from cwd up to
// the enclosing git root.
func TestSkillRootsOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	repo := filepath.Join(t.TempDir(), "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	nested := filepath.Join(repo, "pkg", "deep")
	require.NoError(t, os.MkdirAll(nested, 0o755))

	p, err := Discover(nested)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: m
    api_key: k
skill_path: ~/my-skills
`), 0o644))
	require.NoError(t, p.LoadConfig())

	cfg := p.Config()
	assert.Equal(t, filepath.Join(home, "my-skills"), cfg.SkillPath)
	assert.Equal(t, []string{
		filepath.Join(home, "my-skills"),
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(nested, ".agents", "skills"),
		filepath.Join(repo, "pkg", ".agents", "skills"),
		filepath.Join(repo, ".agents", "skills"),
	}, cfg.SkillPaths)
}

// expandHome only rewrites a leading "~"; everything else passes through.
func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	assert.Equal(t, home, expandHome("~"))
	assert.Equal(t, filepath.Join(home, "a", "b"), expandHome("  ~/a/b  "))
	assert.Equal(t, "/abs/path", expandHome("/abs/path"))
	assert.Equal(t, "relative/path", expandHome("relative/path"))
	// ~user (another account's home) is a real path form; leave it alone.
	assert.Equal(t, "~other/skills", expandHome("~other/skills"))
	assert.Empty(t, expandHome(""))
}

// A .git file (worktree or submodule checkout) marks the root just like a
// .git directory.
func TestIsGitRoot(t *testing.T) {
	dir := t.TempDir()
	assert.False(t, isGitRoot(dir))

	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o755))
	assert.True(t, isGitRoot(dir))

	require.NoError(t, os.Remove(filepath.Join(dir, ".git")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: ../real\n"), 0o644))
	assert.True(t, isGitRoot(dir))
}

// PHI_SKILL_PATH takes the same expansion as the config file value.
func TestLoadConfigEnvSkillPathExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "env-model")
	t.Setenv("PHI_API_KEY", "env-key")
	t.Setenv("PHI_SKILL_PATH", "~/env-skills")

	p, err := Discover("")
	require.NoError(t, err)
	require.NoError(t, p.LoadConfig())
	assert.Equal(t, filepath.Join(home, "env-skills"), p.Config().SkillPath)
}

func TestLoadConfigMissingAPIKey(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte("models:\n  - name: x\n"), 0o644))
	t.Setenv("PHI_API_KEY", "")

	err := p.LoadConfig()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "api_key")
}

func TestLoadConfigConfigFileMissing(t *testing.T) {
	// Env-only setup: no config file, all values from environment.
	p := discoverInTempHome(t)
	t.Setenv("PHI_MODEL", "env-model")
	t.Setenv("PHI_API_KEY", "env-key")

	require.NoError(t, p.LoadConfig())
	assert.Equal(t, "env-model", p.Config().Model().Name)
}

func TestLoadConfigAgentsMaxConcurrent(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want int
	}{
		{name: "absent", want: 0},
		{name: "zero", yaml: "max_concurrent: 0", want: 0},
		{name: "negative", yaml: "max_concurrent: -1", want: 0},
		{name: "positive", yaml: "max_concurrent: 7", want: 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := discoverInTempHome(t)
			config := "models:\n  - name: m\n    api_key: k\n"
			if tt.yaml != "" {
				config += "agents:\n  " + tt.yaml + "\n"
			}
			require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(config), 0o644))

			require.NoError(t, p.LoadConfig())
			assert.Equal(t, tt.want, p.Config().Agents.MaxConcurrent)
		})
	}
}

func TestLoadConfigAgentsEnabled(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: m
    api_key: k
agents:
  enabled: true
`), 0o644))

	require.NoError(t, p.LoadConfig())
	assert.True(t, p.Config().Agents.Enabled)
}

func TestLoadConfigAgentsDisabled(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: m
    api_key: k
agents:
  enabled: false
`), 0o644))

	require.NoError(t, p.LoadConfig())
	assert.False(t, p.Config().Agents.Enabled)
}

func TestLoadConfigAgentsModelsOmitsEnabledKeepsDefaultOn(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: m
    api_key: k
agents:
  models:
    explore: m
`), 0o644))

	require.NoError(t, p.LoadConfig())
	assert.True(t, p.Config().Agents.Enabled)
	assert.Equal(t, "m", p.Config().Agents.Models.Explore)
}

func TestLoadConfigAgentsRoleModels(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: parent
    api_key: k
    default: true
  - name: cheap
    api_key: k
  - name: strong
    api_key: k
agents:
  enabled: true
  models:
    explore: cheap
    review: strong
`), 0o644))

	require.NoError(t, p.LoadConfig())
	cfg := p.Config()
	assert.Equal(t, "cheap", cfg.Agents.Models.Explore)
	assert.Equal(t, "strong", cfg.Agents.Models.Review)
	assert.Empty(t, cfg.Agents.Models.Worker)
}

func TestLoadConfigAgentsRoleModelUnknownKept(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: parent
    api_key: k
agents:
  models:
    explore: missing-model
`), 0o644))

	require.NoError(t, p.LoadConfig())
	assert.Equal(t, "missing-model", p.Config().Agents.Models.Explore)
	_, ok := p.Config().FindModel("missing-model")
	assert.False(t, ok)
}

func TestAgentsRoleModelsForRole(t *testing.T) {
	models := AgentsRoleModels{Explore: "cheap", Review: "strong", Worker: "coding"}

	assert.Equal(t, "cheap", models.ForRole("explore"))
	assert.Equal(t, "strong", models.ForRole("review"))
	assert.Equal(t, "coding", models.ForRole("worker"))
	assert.Equal(t, "cheap", models.ForRole("unknown"))

	assert.Equal(t, map[job.Role]string{
		job.RoleExplore: "cheap",
		job.RoleReview:  "strong",
		job.RoleWorker:  "coding",
	}, models.RoleOverrides())
}

func TestLoadConfigInvalidYAML(t *testing.T) {
	// A malformed config must fail loudly instead of silently degrading to
	// defaults (the old line scanner ignored malformed lines).
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(
		"models: [unclosed\n",
	), 0o644))

	require.Error(t, p.LoadConfig())
}

func TestLoadConfigModelsFlat(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: p
    api_key: pk
    base_url: https://primary.example/v1
    context_window: 1000
    default: true
  - name: a1
    api_key: ak1
    base_url: https://a1.example/v1
  - name: a2
    api_key: ak2
    base_url: https://a2.example/v1
    context_window: 2000
`), 0o644))

	require.NoError(t, p.LoadConfig())
	cfg := p.Config()
	require.Len(t, cfg.Models, 3)
	assert.Equal(t, "p", cfg.Models[0].Name)
	assert.Equal(t, "ak1", cfg.Models[1].APIKey)
	assert.Equal(t, 2000, cfg.Models[2].ContextWindow)
	assert.Equal(t, "p", cfg.DefaultModel)

	// Model() returns the entry marked default, with the skill roots applied.
	m := cfg.Model()
	assert.Equal(t, "p", m.Name)
	assert.Contains(t, m.SkillPaths, p.Global().SkillsDir())

	// Models() lists every entry with the skill roots applied.
	models := cfg.AllModels()
	require.Len(t, models, 3)
	for _, mm := range models {
		assert.Contains(t, mm.SkillPaths, p.Global().SkillsDir())
	}

	// FindModel returns the full per-model connection config.
	a2, ok := cfg.FindModel("a2")
	require.True(t, ok)
	assert.Equal(t, "https://a2.example/v1", a2.BaseURL)
	_, ok = cfg.FindModel("nope")
	assert.False(t, ok)
}

func TestLoadConfigDefaultFallsBackToFirst(t *testing.T) {
	// No entry marked default → the first entry wins.
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: first
    api_key: k1
  - name: second
    api_key: k2
`), 0o644))

	require.NoError(t, p.LoadConfig())
	cfg := p.Config()
	assert.Empty(t, cfg.DefaultModel)
	assert.Equal(t, "first", cfg.Model().Name)
}

func TestLoadConfigAppliesDeepSeekPresets(t *testing.T) {
	p := discoverInTempHome(t)
	require.NoError(t, os.WriteFile(p.Global().ConfigFile(), []byte(`
models:
  - name: deepseek-flash
    api_key: sk-flash
  - name: deepseek-v4-pro
    api_key: sk-pro
    context_window: 50000
    max_tokens: 64000
  - name: deepseek-flash-no-think
    preset: deepseek-flash
    api_key: sk-flash
    think_enabled: false
  - name: gpt-5.5
    api_key: sk-gpt
  - name: gpt-5.5-same-window
    preset: gpt-5.5
    api_key: sk-gpt
    context_window: 1050000
  - name: gpt-5.5-tighter-window
    preset: gpt-5.5
    api_key: sk-gpt
    context_window: 1000000
  - name: gpt-5.5-small-window
    preset: gpt-5.5
    api_key: sk-gpt
    context_window: 200000
  - name: gpt-5.5-custom-window
    preset: gpt-5.5
    api_key: sk-gpt
    context_window: 2000000
  - name: custom-model
    api_key: sk-custom
    base_url: https://custom.example/v1
`), 0o644))

	require.NoError(t, p.LoadConfig())
	cfg := p.Config()

	// deepseek-flash: only name + api_key → preset fills the rest.
	flash, ok := cfg.FindModel("deepseek-flash")
	require.True(t, ok)
	assert.Equal(t, "https://api.deepseek.com", flash.BaseURL)
	assert.Equal(t, 1_048_576, flash.ContextWindow)
	assert.Equal(t, 393_216, flash.MaxTokens, "preset supplies the output limit")
	assert.True(t, flash.ImageEnabled, "flash supports image input")

	// deepseek-v4-pro: explicit context_window overrides the preset; image
	// stays off because v4-pro has no image understanding.
	pro, ok := cfg.FindModel("deepseek-v4-pro")
	require.True(t, ok)
	assert.Equal(t, "https://api.deepseek.com", pro.BaseURL)
	assert.Equal(t, 50_000, pro.ContextWindow, "explicit context_window overrides preset")
	assert.Equal(t, 64_000, pro.MaxTokens, "explicit max_tokens overrides preset")
	assert.False(t, pro.ImageEnabled, "v4-pro has no image understanding")

	noThink, ok := cfg.FindModel("deepseek-flash-no-think")
	require.True(t, ok)
	assert.False(t, noThink.Think.Enabled)
	assert.Equal(t, core.Off, noThink.Think.Mode, "think_enabled: false sets mode to off")

	// gpt-5.5 inherits both total context window and tighter input limit;
	// restating or tightening above InputLimit preserves it, while expanding
	// past the preset window or capping at/below InputLimit clears it.
	gpt, ok := cfg.FindModel("gpt-5.5")
	require.True(t, ok)
	assert.Equal(t, 1_050_000, gpt.ContextWindow)
	assert.Equal(t, 922_000, gpt.InputLimit)
	assert.Equal(t, 922_000, gpt.CompactionWindow())

	gptSame, ok := cfg.FindModel("gpt-5.5-same-window")
	require.True(t, ok)
	assert.Equal(t, 1_050_000, gptSame.ContextWindow)
	assert.Equal(t, 922_000, gptSame.InputLimit, "restating the preset context_window keeps InputLimit")
	assert.Equal(t, 922_000, gptSame.CompactionWindow())

	gptTighter, ok := cfg.FindModel("gpt-5.5-tighter-window")
	require.True(t, ok)
	assert.Equal(t, 1_000_000, gptTighter.ContextWindow)
	assert.Equal(t, 922_000, gptTighter.InputLimit, "tightening above InputLimit keeps InputLimit")
	assert.Equal(t, 922_000, gptTighter.CompactionWindow())

	gptSmall, ok := cfg.FindModel("gpt-5.5-small-window")
	require.True(t, ok)
	assert.Equal(t, 200_000, gptSmall.ContextWindow)
	assert.Zero(t, gptSmall.InputLimit, "capping below InputLimit clears preset input limit")
	assert.Equal(t, 200_000, gptSmall.CompactionWindow())

	gptCustom, ok := cfg.FindModel("gpt-5.5-custom-window")
	require.True(t, ok)
	assert.Equal(t, 2_000_000, gptCustom.ContextWindow)
	assert.Zero(t, gptCustom.InputLimit, "larger context_window clears preset input limit")
	assert.Equal(t, 2_000_000, gptCustom.CompactionWindow())

	// Unknown names keep the generic OpenAI fallback and no preset.
	custom, ok := cfg.FindModel("custom-model")
	require.True(t, ok)
	assert.Equal(t, "https://custom.example/v1", custom.BaseURL)
	assert.Zero(t, custom.ContextWindow)
	assert.Zero(t, custom.MaxTokens, "no preset and no max_tokens leaves the compaction default")
	assert.False(t, custom.ImageEnabled)
}
