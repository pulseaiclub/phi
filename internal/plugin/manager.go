package plugin

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

type Diagnostic struct {
	PluginID string
	Phase    string
	Err      error
}

func (d Diagnostic) Error() string {
	if d.PluginID == "" {
		return fmt.Sprintf("plugin phase %s: %v", d.Phase, d.Err)
	}
	return fmt.Sprintf("plugin %q phase %s: %v", d.PluginID, d.Phase, d.Err)
}

type Snapshot struct {
	Runtimes     []*PluginRuntime
	Tools        []tooldef.Tool
	toolRuntimes []*PluginRuntime
	Diagnostics  []Diagnostic
}

type PluginManager struct {
	root       string
	loadMu     sync.Mutex
	mu         sync.Mutex
	runtimes   []*PluginRuntime
	generation uint64
}

func NewPluginManager(root string) *PluginManager { return &PluginManager{root: root} }

func (m *PluginManager) Load(ctx context.Context, packages []Package) (*Snapshot, error) {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	if err := validatePackages(packages); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	m.generation++
	generation := m.generation
	old := m.runtimes
	m.runtimes = nil
	m.mu.Unlock()
	// Best effort: the old generation is already replaced; its close errors are not load errors.
	_ = closeRuntimes(old)
	snapshot := &Snapshot{}
	for _, pkg := range packages {
		if err := ctx.Err(); err != nil {
			snapshot.Diagnostics = append(snapshot.Diagnostics, Diagnostic{PluginID: pkg.Name, Phase: "load", Err: err})
			continue
		}
		runtime, tools, err := m.loadOne(ctx, pkg, generation)
		if err != nil {
			phase := "load"
			if _, isSetup := errors.AsType[*setupError](err); isSetup {
				phase = "setup"
			}
			snapshot.Diagnostics = append(snapshot.Diagnostics, Diagnostic{PluginID: pkg.Name, Phase: phase, Err: err})
			continue
		}
		snapshot.Runtimes = append(snapshot.Runtimes, runtime)
		snapshot.Tools = append(snapshot.Tools, tools...)
		for range tools {
			snapshot.toolRuntimes = append(snapshot.toolRuntimes, runtime)
		}
	}
	registerTools(snapshot)
	m.mu.Lock()
	m.runtimes = append([]*PluginRuntime(nil), snapshot.Runtimes...)
	m.mu.Unlock()
	return snapshot, nil
}

func (m *PluginManager) Close() error {
	if m == nil {
		return nil
	}
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	m.mu.Lock()
	runtimes := m.runtimes
	m.runtimes = nil
	m.mu.Unlock()
	return closeRuntimes(runtimes)
}

func validatePackages(packages []Package) error {
	seen := make(map[string]struct{}, len(packages))
	for i, pkg := range packages {
		if strings.TrimSpace(pkg.Name) == "" {
			return fmt.Errorf("package %d: name is required", i)
		}
		if !packageNamePattern.MatchString(pkg.Name) {
			return fmt.Errorf("package %d: invalid name %q; use letters, numbers, '.', '-' or '_'", i, pkg.Name)
		}
		if strings.TrimSpace(pkg.Root) == "" {
			return fmt.Errorf("package %d (%s): root is required", i, pkg.Name)
		}
		if _, ok := seen[pkg.Name]; ok {
			return fmt.Errorf("package %d: duplicate package name %q", i, pkg.Name)
		}
		seen[pkg.Name] = struct{}{}
	}
	return nil
}

func (m *PluginManager) loadOne(
	ctx context.Context,
	pkg Package,
	generation uint64,
) (*PluginRuntime, []tooldef.Tool, error) {
	root := pkg.Root
	if !filepath.IsAbs(root) {
		root = filepath.Join(m.root, root)
	}
	env := lug.NewWithLibraries(
		lug.BaseLibrary,
		lug.StringLibrary,
		lug.TableLibrary,
		lug.LoadLibrary,
		lug.PackageLibrary,
	)
	env.SetContext(ctx)
	runtime := &PluginRuntime{Env: env, Generation: generation}
	ok := false
	defer func() {
		if !ok {
			_ = runtime.Close()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	env.Set("plugin_package_path", lug.String(pluginPackagePath(root)))
	env.Set("plugin_entry", lug.String(pkg.Name))
	rets, err := lug.DoString(env, `package.path = plugin_package_path
return require(plugin_entry)`)
	if err != nil {
		return nil, nil, fmt.Errorf("require %q: %w", pkg.Name, err)
	}
	if len(rets) == 0 {
		return nil, nil, fmt.Errorf("entry %q returned no module", pkg.Name)
	}
	module := rets[0].Table()
	if module == nil {
		return nil, nil, fmt.Errorf("entry %q returned %s, want table", pkg.Name, rets[0].Type())
	}
	metadata, err := readMetadata(module, pkg.Name)
	if err != nil {
		return nil, nil, fmt.Errorf("entry %q: %w", pkg.Name, err)
	}
	runtime.Metadata = metadata
	tools, err := setupTools(env, module, runtime)
	if err != nil {
		return nil, nil, &setupError{err: fmt.Errorf("entry %q setup: %w", pkg.Name, err)}
	}
	ok = true
	return runtime, tools, nil
}

func registerTools(snapshot *Snapshot) {
	seen := make(map[string][]int)
	for i, tool := range snapshot.Tools {
		seen[tool.Definition.Name] = append(seen[tool.Definition.Name], i)
	}
	bad := make(map[*PluginRuntime]bool)
	for i, tool := range snapshot.Tools {
		indices := seen[tool.Definition.Name]
		if len(indices) < 2 || indices[0] != i {
			continue
		}
		for _, duplicate := range indices {
			runtime := snapshot.toolRuntimes[duplicate]
			bad[runtime] = true
			snapshot.Diagnostics = append(
				snapshot.Diagnostics,
				Diagnostic{
					PluginID: runtime.Metadata.ID,
					Phase:    "register",
					Err:      fmt.Errorf("duplicate tool name %q", tool.Definition.Name),
				},
			)
		}
	}
	if len(bad) == 0 {
		return
	}
	newTools := make([]tooldef.Tool, 0, len(snapshot.Tools))
	newAssoc := make([]*PluginRuntime, 0, len(snapshot.Tools))
	newRuntimes := make([]*PluginRuntime, 0, len(snapshot.Runtimes))
	for i, tool := range snapshot.Tools {
		if !bad[snapshot.toolRuntimes[i]] {
			newTools = append(newTools, tool)
			newAssoc = append(newAssoc, snapshot.toolRuntimes[i])
		}
	}
	for _, runtime := range snapshot.Runtimes {
		if bad[runtime] {
			_ = runtime.Close()
		} else {
			newRuntimes = append(newRuntimes, runtime)
		}
	}
	snapshot.Tools, snapshot.toolRuntimes, snapshot.Runtimes = newTools, newAssoc, newRuntimes
}

func closeRuntimes(runtimes []*PluginRuntime) error {
	var errs []error
	for _, runtime := range runtimes {
		if err := runtime.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return joinErrors(errs)
}

func joinErrors(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("close plugin runtimes: %v", errs)
}
