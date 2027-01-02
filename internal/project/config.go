package project

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/llm"
	"github.com/pulseaiclub/phi/internal/project/model"
)

// Config is the project-level configuration loaded from ~/.phi/config.yaml.
// All models live in one flat list under the models key; DefaultModel names
// the entry used to start sessions (empty → the first entry).
type Config struct {
	Models       []core.ModelConfig
	DefaultModel string // name of the default model; "" → first entry
	// ThemeName is the built-in TUI palette to start with, spelled as in
	// components.ThemeNames; the loader fills in the default when the theme
	// key is absent.
	ThemeName string
	// SkillPath is the configured skill_path with "~" expanded; empty falls
	// back to ~/.phi/skills.
	SkillPath string
	// SkillPaths lists every root the agent reads skills from, in priority
	// order: SkillPath, then the .agents/skills locations.
	SkillPaths []string
	// AgentPaths lists every root the agent reads sub-agent role specs from,
	// in priority order: project .phi/agents locations, then ~/.phi/agents.
	AgentPaths []string
	Agents     AgentsConfig
	// Plugins lists plugin roots to load at startup: each root holds plugin
	// packages plus an optional sdk/ library. Resolved by the loader; the key
	// absent means project .phi/plugins (cwd up to the git root) plus
	// ~/.phi/plugins, and a non-empty key replaces that discovery entirely.
	Plugins []string
}

// AgentsConfig controls whether the main agent may spawn sub-agents
// (agent_spawn / agent_wait / …). Default is enabled; set enabled: false
// to keep ordinary sessions lean and avoid loading the extra tool schemas.
type AgentsConfig struct {
	Enabled bool // true when absent from config
	// MaxConcurrent limits active sub-agent jobs. Zero uses the default of 4.
	MaxConcurrent int
	// Models names optional per-role defaults (explore|review|worker).
	// Empty → inherit the parent session model.
	Models AgentsRoleModels
}

// AgentsRoleModels maps sub-agent roles to configured model names.
type AgentsRoleModels struct {
	Explore string `yaml:"explore,omitempty"`
	Review  string `yaml:"review,omitempty"`
	Worker  string `yaml:"worker,omitempty"`
}

// ForRole returns the configured model name for a sub-agent role.
func (m AgentsRoleModels) ForRole(role job.Role) string {
	switch job.NormalizeRole(string(role)) {
	case job.RoleReview:
		return m.Review
	case job.RoleWorker:
		return m.Worker
	default:
		return m.Explore
	}
}

// RoleOverrides returns configured non-empty model names keyed by sub-agent role.
func (m AgentsRoleModels) RoleOverrides() map[job.Role]string {
	overrides := make(map[job.Role]string, 3)
	for role, name := range map[job.Role]string{
		job.RoleExplore: m.Explore,
		job.RoleReview:  m.Review,
		job.RoleWorker:  m.Worker,
	} {
		if name != "" {
			overrides[role] = name
		}
	}
	return overrides
}

// Model returns the default model config with the skill/agent roots and budget applied, ready
// for agent.NewEngine.
func (c *Config) Model() core.ModelConfig {
	m := *c.defaultEntry()
	m.SkillPaths = c.SkillPaths
	m.AgentPaths = c.AgentPaths
	return m
}

// Theme returns the built-in palette ThemeName denotes. An unknown name falls
// back to the product default: loadConfig rejects those, so only a hand-built
// Config lands here.
func (c *Config) Theme() components.Theme {
	th, ok := components.ThemeByName(c.ThemeName)
	if !ok {
		return components.DefaultTheme()
	}
	return th
}

// AllModels returns every configured model with the skill roots and budget applied — the
// complete set of switchable models. Plugin-registered models are appended;
// a config entry with the same name wins (e.g. to add an api_key to a
// plugin-declared provider model).
func (c *Config) AllModels() []core.ModelConfig {
	extra := model.ExtraModels()
	all := make([]core.ModelConfig, 0, len(c.Models)+len(extra))
	all = append(all, c.Models...)
	configured := make(map[string]bool, len(c.Models))
	for _, m := range c.Models {
		configured[strings.ToLower(m.Name)] = true
	}
	for _, m := range extra {
		if !configured[strings.ToLower(m.Name)] {
			all = append(all, m)
		}
	}
	for i := range all {
		all[i].SkillPaths = c.SkillPaths
		all[i].AgentPaths = c.AgentPaths
	}
	return all
}

// FindModel returns the configured model whose name matches, so callers can
// switch to it with its own api_key/base_url/context_window.
func (c *Config) FindModel(name string) (core.ModelConfig, bool) {
	for _, m := range c.AllModels() {
		if m.Name == name {
			return m, true
		}
	}
	return core.ModelConfig{}, false
}

// defaultEntry returns the default model entry (DefaultModel by name, else
// the first entry), creating one if the config has no models yet so env-only
// setups can still apply PHI_* overrides.
func (c *Config) defaultEntry() *core.ModelConfig {
	if c.DefaultModel != "" {
		for i := range c.Models {
			if c.Models[i].Name == c.DefaultModel {
				return &c.Models[i]
			}
		}
	}
	if len(c.Models) > 0 {
		return &c.Models[0]
	}
	c.Models = append(c.Models, core.ModelConfig{})
	return &c.Models[0]
}

// loadConfig reads the config file, applies environment overrides, and fills
// in defaults. A missing file yields a zero Config so env-only setups work.
func loadConfig(global GlobalLayout, cwd string) (*Config, error) {
	cfg, err := parseConfigFileWithEnv(global.ConfigFile(), true)
	if err != nil {
		return nil, err
	}
	if len(cfg.Models) == 0 {
		return nil, fmt.Errorf("missing models (add at least one model in %s)", global.ConfigFile())
	}
	def := cfg.defaultEntry()
	if def.Name == "" {
		return nil, fmt.Errorf("missing model name (set PHI_MODEL or models[].name in %s)", global.ConfigFile())
	}
	if def.APIKey == "" {
		return nil, fmt.Errorf("missing api_key (set PHI_API_KEY or models[].api_key in %s)", global.ConfigFile())
	}
	// A "~" in skill_path is expanded before anything stats the path: both the
	// docs and the settings screen hand out ~-prefixed paths, and a literal
	// "~/…" fails os.Stat silently, so it would load zero skills with no
	// warning at all.
	cfg.SkillPath = expandHome(cfg.SkillPath)
	if cfg.SkillPath == "" {
		cfg.SkillPath = global.SkillsDir()
	}
	cfg.SkillPaths = resolveSkillPaths(cfg.SkillPath, global, cwd)
	cfg.AgentPaths = resolveAgentPaths(global, cwd)
	cfg.Plugins = resolvePluginRoots(global, cfg.Plugins, cwd)
	return cfg, nil
}

// pluginDirName is the per-root directory holding plugin packages — project
// .phi/plugins plus the user-level ~/.phi/plugins.
const pluginDirName = "plugins"

// DiscoverPluginRoots resolves plugin paths without initializing Phi or requiring a model.
func DiscoverPluginRoots() ([]string, error) {
	p, err := resolveProject("")
	if err != nil {
		return nil, err
	}
	doc, err := ReadConfigDoc(p.global.ConfigFile())
	if err != nil {
		return nil, err
	}
	return resolvePluginRoots(p.global, doc.Plugins, p.root), nil
}

// UserPluginRoot returns the default install and remove target without reading config or creating directories.
func UserPluginRoot() (string, error) {
	p, err := resolveProject("")
	if err != nil {
		return "", err
	}
	return p.global.PluginsDir(), nil
}

// PluginInstallRoot returns the user plugin root if the active config permits loading it.
func PluginInstallRoot() (string, error) {
	p, err := resolveProject("")
	if err != nil {
		return "", err
	}
	configPath := p.global.ConfigFile()
	doc, err := ReadConfigDoc(configPath)
	if err != nil {
		return "", err
	}
	root := p.global.PluginsDir()
	if len(doc.Plugins) == 0 {
		return root, nil
	}
	for _, configured := range resolvePluginRoots(p.global, doc.Plugins, p.root) {
		if samePluginRoot(root, configured) {
			return root, nil
		}
	}
	// %s, not %q: %q escapes path separators, so Windows paths are not copy-pasteable.
	return "", fmt.Errorf(
		"custom plugins paths in %s exclude %s; add it to the plugins list before installing",
		configPath,
		root,
	)
}

func samePluginRoot(a, b string) bool {
	for a != b {
		left, leftErr := os.Stat(a)
		right, rightErr := os.Stat(b)
		if leftErr == nil && rightErr == nil {
			return os.SameFile(left, right)
		}
		if !os.IsNotExist(leftErr) || !os.IsNotExist(rightErr) {
			return false
		}
		// Missing suffixes can match if their existing parents are aliases.
		// Split without cleaning: a symlink followed by '..' may change the parent.
		parentA, baseA := filepath.Split(strings.TrimRightFunc(a, isPathSeparator))
		parentB, baseB := filepath.Split(strings.TrimRightFunc(b, isPathSeparator))
		if baseA != baseB {
			return false
		}
		a, b = cmp.Or(parentA, "."), cmp.Or(parentB, ".")
	}
	return true
}

func isPathSeparator(r rune) bool { return r == '/' || r == filepath.Separator }

// resolvePluginRoots returns the ordered plugin roots. An explicit config
// plugins key replaces discovery entirely: "~" expanded, blanks dropped.
// Otherwise project .phi/plugins from cwd up to the enclosing git root come
// first, then ~/.phi/plugins — earlier roots win, so a project overrides the
// user-level plugin of the same name. Missing roots are harmless: a
// directory that does not exist simply loads no packages.
func resolvePluginRoots(global GlobalLayout, configured []string, cwd string) []string {
	if len(configured) > 0 {
		out := make([]string, 0, len(configured))
		for _, root := range configured {
			if root = strings.TrimSpace(root); root != "" {
				out = append(out, expandHome(root))
			}
		}
		return out
	}
	var roots []string
	for _, dir := range append(
		ancestorRelDirs(cwd, filepath.Join(".phi", pluginDirName)),
		global.PluginsDir(),
	) {
		dir = filepath.Clean(strings.TrimSpace(dir))
		if dir != "" && !slices.Contains(roots, dir) {
			roots = append(roots, dir)
		}
	}
	return roots
}

// parseConfigFileWithEnv reads models and skill_path from the YAML config file.
// A missing file yields a zero Config; a malformed file is an error so bad
// config never silently degrades to defaults.
func parseConfigFileWithEnv(path string, withEnv bool) (*Config, error) {
	cfg := &Config{Agents: AgentsConfig{Enabled: true}}

	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	// Pointer fields distinguish "key absent" from "zero value", so per-key
	// defaults survive decoding and are only overridden by keys that are actually
	// present.
	var raw ConfigDoc
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	// Resolve defaults for the effective model, including env-only setups.
	if withEnv {
		applyEnvOverrides(&raw)
	}

	for _, m := range raw.Models {
		mc, err := ResolveModelDoc(m)
		if err != nil {
			return nil, fmt.Errorf("model %q: %w", m.Name, err)
		}
		if m.Default && cfg.DefaultModel == "" {
			cfg.DefaultModel = mc.Name
		}
		cfg.Models = append(cfg.Models, mc)
	}
	cfg.Plugins = raw.Plugins
	if raw.SkillPath != nil {
		cfg.SkillPath = *raw.SkillPath
	}

	if raw.Agents != nil {
		if raw.Agents.Enabled != nil {
			cfg.Agents.Enabled = *raw.Agents.Enabled
		}
		if raw.Agents.MaxConcurrent != nil && *raw.Agents.MaxConcurrent > 0 {
			cfg.Agents.MaxConcurrent = *raw.Agents.MaxConcurrent
		}
		if raw.Agents.Models != nil {
			cfg.Agents.Models = AgentsRoleModels{
				Explore: strings.TrimSpace(raw.Agents.Models.Explore),
				Review:  strings.TrimSpace(raw.Agents.Models.Review),
				Worker:  strings.TrimSpace(raw.Agents.Models.Worker),
			}
		}
	}
	theme, err := ResolveThemeName(raw.Theme)
	if err != nil {
		return nil, fmt.Errorf("theme: %w", err)
	}
	cfg.ThemeName = theme
	return cfg, nil
}

// ResolveThemeName canonicalizes the theme key for the loader and the editor:
// empty is the product default, a display name or alias (any case) maps to
// its ThemeNames spelling, and anything else is an error so a typo never
// silently loads another palette.
func ResolveThemeName(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return components.DefaultThemeName(), nil
	}
	canonical, ok := components.CanonicalThemeName(name)
	if !ok {
		return "", fmt.Errorf("unknown theme %q; use one of: %s",
			name, strings.ToLower(strings.Join(components.ThemeNames(), ", ")))
	}
	return canonical, nil
}

// ResolveModelDoc resolves defaults and validates overrides for the runtime and editor.
func ResolveModelDoc(m ModelDoc) (core.ModelConfig, error) {
	cfg := core.ModelConfig{
		Name: m.Name, Preset: m.Preset, APIKey: m.APIKey, BaseURL: m.BaseURL,
		API:               core.RouterType(m.API),
		RequestParameters: m.RequestParameters,
	}
	// Explicit fields below override preset defaults.
	preset, ok := model.LookupBound(m.Preset, m.Name)
	if m.Preset != "" && !ok {
		return core.ModelConfig{}, fmt.Errorf("unknown preset %q; use a built-in model name", m.Preset)
	}
	if ok {
		pc := preset.Config
		if cfg.BaseURL == "" {
			cfg.BaseURL = pc.BaseURL
		}
		if pc.ContextWindow > 0 {
			cfg.ContextWindow = pc.ContextWindow
		}
		if pc.InputLimit > 0 {
			cfg.InputLimit = pc.InputLimit
		}
		if pc.MaxTokens > 0 {
			cfg.MaxTokens = pc.MaxTokens
		}
		cfg.ImageEnabled = pc.ImageEnabled
		if cfg.API == "" {
			cfg.API = pc.API
		}
		cfg.Think = pc.Think
	}
	if m.ContextWindow != nil && *m.ContextWindow > 0 {
		cfg.ContextWindow = *m.ContextWindow
		// Keep the preset's InputLimit when tightening ContextWindow to a value
		// still above InputLimit (e.g. a 1M gateway cap on a 1.05M / 922K
		// preset); clear it when expanding the window or capping at/below InputLimit.
		if !ok || *m.ContextWindow > preset.Config.ContextWindow || *m.ContextWindow <= preset.Config.InputLimit {
			cfg.InputLimit = 0
		}
	}
	if m.MaxTokens != nil && *m.MaxTokens > 0 {
		cfg.MaxTokens = *m.MaxTokens
	}
	if m.ImageEnabled != nil {
		cfg.ImageEnabled = *m.ImageEnabled
	}
	if m.ThinkEnabled != nil {
		cfg.Think.Enabled = *m.ThinkEnabled
		if !cfg.Think.Enabled {
			cfg.Think.Mode = core.Off
		}
	}
	if m.ThinkLevel != "" {
		cfg.Think.Mode = core.ThinkMode(m.ThinkLevel)
		cfg.Think.Enabled = cfg.Think.Mode != core.Off
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	if err := model.ValidateThinking(cfg); err != nil {
		return cfg, err
	}
	if err := llm.ValidateRequestParameters(cfg.RequestParameters, cfg.API); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func applyEnvOverrides(doc *ConfigDoc) {
	index := 0
	for i, m := range doc.Models {
		if m.Default {
			index = i
			break
		}
	}
	modelEnv := firstEnv("PHI_MODEL")
	if modelEnv != "" && len(doc.Models) == 0 {
		doc.Models = append(doc.Models, ModelDoc{})
		doc.Models[0].Name = modelEnv
		doc.Models[0].Default = true
	}
	entry := func() *ModelDoc {
		if len(doc.Models) == 0 {
			doc.Models = append(doc.Models, ModelDoc{})
		}
		return &doc.Models[index]
	}
	if v := firstEnv("PHI_API_KEY"); v != "" {
		entry().APIKey = v
	}
	if v := firstEnv("PHI_BASE_URL"); v != "" {
		entry().BaseURL = v
	}
	if v := firstEnv("PHI_SKILL_PATH"); v != "" {
		doc.SkillPath = &v
	}
	if v := firstEnv("PHI_THINK_LEVEL"); v != "" {
		entry().ThinkLevel = v
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}
