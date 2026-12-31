package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/agent/prompt"
	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/palette"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/project"
	modelcfg "github.com/pulseaiclub/phi/internal/project/model"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

type stubSettingsComposer struct{ name string }

func (s *stubSettingsComposer) SetModelLabel(name, _ string) { s.name = name }

// Switching models must move the footer's context window too: it starts as the
// default model's window, so a 1M model would otherwise report fill against 192k.
func newSettingsController(t *testing.T, bus *controller.Bus, proj *project.Project) *controller.EngineController {
	t.Helper()
	require.NoError(t, proj.LoadConfig())
	config := proj.Config()
	modelCfg := config.Model()
	roleModels := config.Agents.Models.RoleOverrides()
	sess, err := agent.NewSession(
		agent.WithCwd(proj.Root()),
		agent.WithSessionDir(proj.SessionDir()),
		agent.WithPersist(true),
		agent.WithModel(modelCfg.Name),
	)
	require.NoError(t, err)
	jobs, err := agent.NewJobManager(
		proj.JobsDir(),
		map[job.Role]core.ModelConfig{job.RoleExplore: modelCfg, job.RoleReview: modelCfg, job.RoleWorker: modelCfg},
		job.WithMaxConcurrent(config.Agents.MaxConcurrent),
	)
	require.NoError(t, err)
	mcpPool, err := mcp.LoadPool(proj.MCPConfigFile())
	require.NoError(t, err)
	var runtimeJobs *job.Manager
	if config.Agents.Enabled {
		runtimeJobs = jobs
	}
	base := tools.DefaultTools(mcpPool, modelCfg.SkillPaths...)
	base = append(base, tools.ExtraTools()...)
	if runtimeJobs != nil {
		base = append(
			base,
			agenttool.AgentTools(
				agenttool.WithManager(runtimeJobs),
				agenttool.WithParentID(sess.ID),
				agenttool.WithCatalog(agent.RoleCatalog(config.AgentPaths)),
			)...)
	}
	defs := tooldef.Definitions(base)
	system := prompt.Build(
		sess.Cwd(),
		modelCfg.SkillPaths,
		runtimeJobs != nil,
		agent.AgentsCatalogLine(config.AgentPaths),
		0,
		nil,
	)
	eng, err := agent.NewEngine(
		modelCfg,
		sess,
		llmclient.NewClient(modelCfg, modelcfg.HooksForConfig(modelCfg), defs, system),
		agent.NewExecutor(tooldef.NewRegistry(base), sess.Cwd()),
	)
	require.NoError(t, err)
	ctrl, err := controller.NewController(
		bus,
		proj,
		modelCfg,
		roleModels,
		config.Agents.Enabled,
		sess,
		jobs,
		mcpPool,
		eng,
	)
	require.NoError(t, err)
	return ctrl
}

func TestSetModelUpdatesFooterContextWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "")
	t.Setenv("PHI_API_KEY", "")
	t.Setenv("PHI_BASE_URL", "")

	confDir := filepath.Join(home, ".phi")
	require.NoError(t, os.MkdirAll(confDir, 0o755))
	cfg := "" +
		"models:\n" +
		"  - name: small-model\n" +
		"    api_key: k\n" +
		"    base_url: http://127.0.0.1:9\n" +
		"    context_window: 192000\n" +
		"    default: true\n" +
		"  - name: big-model\n" +
		"    api_key: k\n" +
		"    base_url: http://127.0.0.1:9\n" +
		"    context_window: 1000000\n"
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "config.yaml"), []byte(cfg), 0o600))

	cwd := t.TempDir()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	bus := controller.NewBus(nil)
	ctrl := newSettingsController(t, bus, proj)
	t.Cleanup(ctrl.Close)
	require.Equal(t, 192000, ctrl.ContextWindow())

	comp := &stubSettingsComposer{}
	s := &SettingsCommands{Ctrl: ctrl, Bus: bus, Composer: comp}
	s.setModel("big-model")

	assert.Equal(t, "big-model", comp.name)
	assert.Equal(t, 1_000_000, ctrl.ContextWindow())

	s.setModel("small-model")
	require.True(t, s.saveModel("big-model"))
	assert.Equal(t, "big-model", comp.name)
}

// Every settings picker marks the live value with the shared dot, so the
// Register wiring (which reads Ctrl state) is exercised end to end.
func TestSettingsPaletteMarksCurrentValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "")
	t.Setenv("PHI_API_KEY", "")
	t.Setenv("PHI_BASE_URL", "")

	confDir := filepath.Join(home, ".phi")
	require.NoError(t, os.MkdirAll(confDir, 0o755))
	cfg := "" +
		"models:\n" +
		"  - name: small-model\n" +
		"    api_key: k\n" +
		"    base_url: http://127.0.0.1:9\n" +
		"    default: true\n" +
		"  - name: big-model\n" +
		"    api_key: k\n" +
		"    base_url: http://127.0.0.1:9\n"
	require.NoError(t, os.WriteFile(filepath.Join(confDir, "config.yaml"), []byte(cfg), 0o600))

	cwd := t.TempDir()
	proj, err := project.Discover(cwd)
	require.NoError(t, err)
	bus := controller.NewBus(nil)
	ctrl := newSettingsController(t, bus, proj)
	t.Cleanup(ctrl.Close)

	s := &SettingsCommands{Ctrl: ctrl, Bus: bus, ModelNames: []string{"small-model", "big-model"}}
	r := NewCommandRegistry()
	s.Register(r)
	byID := map[string]palette.PaletteCommand{}
	for _, c := range r.BuildPalette(nil) {
		byID[c.ID] = c
	}

	model := byID["settings-model"]
	require.Len(t, model.Submenu, 2)
	require.Equal(t, "small-model", ctrl.ModelName())
	assert.Equal(t, chrome.CurrentMarker(true)+"small-model", model.Submenu[0].Verb)
	assert.Equal(t, chrome.CurrentMarker(false)+"big-model", model.Submenu[1].Verb)

	// The startup theme is marked before any palette switch.
	theme := byID["settings-theme"]
	require.NotEmpty(t, theme.Submenu)
	assert.Equal(t, chrome.CurrentMarker(true)+"Dark (builtin)", theme.Submenu[0].Verb)

	// No per-role override configured, so each role inherits the parent.
	agents := byID["settings-agents"]
	require.Len(t, agents.Submenu, 3)
	explore := agents.Submenu[2].Submenu[0]
	require.NotEmpty(t, explore.Submenu)
	assert.Equal(t, chrome.CurrentMarker(true)+"(inherit parent)", explore.Submenu[0].Verb)
}

// The startup theme comes from config.yaml and is what the palette marks; Ctrl+S
// on a theme row writes the pick back as the new startup theme.
func TestThemePaletteStartsFromConfigAndSaves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PHI_MODEL", "")
	t.Setenv("PHI_API_KEY", "")
	t.Setenv("PHI_BASE_URL", "")

	confDir := filepath.Join(home, ".phi")
	require.NoError(t, os.MkdirAll(confDir, 0o755))
	path := filepath.Join(confDir, "config.yaml")
	cfg := "theme: sakura\nmodels:\n  - name: m\n    api_key: k\n"
	require.NoError(t, os.WriteFile(path, []byte(cfg), 0o600))

	proj, err := project.Discover(t.TempDir())
	require.NoError(t, err)
	bus := controller.NewBus(nil)
	ctrl := newSettingsController(t, bus, proj)
	t.Cleanup(ctrl.Close)
	assert.Equal(t, "Pink", proj.Config().ThemeName)

	// NewEditor derives the picker's seed from the Theme value it was given.
	themeName, ok := components.ThemeNameOf(proj.Config().Theme())
	require.True(t, ok)
	b := NewBuiltinRegistry(
		NewCommandRegistry(),
		bus,
		ctrl,
		&stubBuiltinComposer{},
		nil,
		"",
		nil,
		nil,
		"",
		"",
		themeName,
		nil,
		nil,
	)
	themeCmd := themePaletteByID(t, b)
	require.Len(t, themeCmd.Submenu, len(components.ThemeNames()))
	assert.Equal(t, chrome.CurrentMarker(false)+"Dark (builtin)", themeCmd.Submenu[0].Verb)
	assert.Equal(t, chrome.CurrentMarker(true)+"Pink (builtin)", themeCmd.Submenu[2].Verb)

	require.True(t, themeCmd.Submenu[1].OnSave())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "theme: Darcula\n")
	assert.Contains(t, string(data), "name: m", "saving a theme keeps the models")
	// Saving also switches this session: the editor gets the ThemeMsg, the user
	// gets the confirmation.
	var applied, confirmed string
	for _, m := range bus.Drain() {
		switch m := m.(type) {
		case controller.ThemeMsg:
			applied = m.Name
		case controller.ToastMsg:
			confirmed = m.Message
		}
	}
	assert.Equal(t, "Darcula", applied)
	assert.Equal(t, "Default theme: Darcula", confirmed)
	// The palette now marks the saved theme as the current one.
	assert.Equal(t, chrome.CurrentMarker(true)+"Darcula (builtin)", themePaletteByID(t, b).Submenu[1].Verb)

	// A write the file cannot accept is refused and reported, not swallowed:
	// a directory squatting on the backup path makes the backup step fail.
	require.NoError(t, os.Remove(path+".bak"))
	require.NoError(t, os.Mkdir(path+".bak", 0o700))
	require.False(t, themeCmd.Submenu[3].OnSave())
	assert.Contains(t, drainToast(t, bus), "backup config")
}

// themePaletteByID builds the registry's palette and returns the theme entry.
func themePaletteByID(t *testing.T, b *Builtin) palette.PaletteCommand {
	t.Helper()
	for _, c := range b.Registry.BuildPalette(nil) {
		if c.ID == "settings-theme" {
			return c
		}
	}
	t.Fatalf("no settings-theme palette command")
	return palette.PaletteCommand{}
}

// A configured model named "inherit" must not share the synthetic row's ID:
// the palette resolves by ID with first-match wins, so a collision would run
// the inherit callback and clear the override instead of setting the model.
func TestAgentsModelNamedInheritKeepsItsOwnRow(t *testing.T) {
	var gotRole, gotModel string
	cmd := buildAgentsPalette(nil,
		func(role, name string) { gotRole, gotModel = role, name },
		[]string{"inherit"}, true, nil)

	explore := cmd.Submenu[2].Submenu[0] // roles live under the models node
	require.Len(t, explore.Submenu, 2)
	synthetic, configured := explore.Submenu[0], explore.Submenu[1]
	assert.NotEqual(t, synthetic.ID, configured.ID)

	synthetic.Run()
	assert.Equal(t, "explore", gotRole)
	assert.Empty(t, gotModel, "the synthetic row clears the override")

	configured.Run()
	assert.Equal(t, "explore", gotRole)
	assert.Equal(t, "inherit", gotModel, "the configured row sets the model")
}
