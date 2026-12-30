package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pulseaiclub/lug"
)

// PluginManager loads plugin packages into generations: each Load replaces the
// previous generation of runtimes wholesale.
type PluginManager struct {
	root       string
	loadMu     sync.Mutex
	mu         sync.Mutex
	runtimes   []*PluginRuntime
	generation uint64
}

func NewPluginManager(root string) *PluginManager { return &PluginManager{root: root} }

// Load validates the package list, replaces the previous generation, and loads
// each package. Packages that fail contribute diagnostics, never partial
// declarations; conflicting declarations drop the whole plugin.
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
	snapshot := newSnapshot()
	for _, pkg := range packages {
		if err := ctx.Err(); err != nil {
			snapshot.Diagnostics = append(snapshot.Diagnostics, Diagnostic{PluginID: pkg.Name, Phase: "load", Err: err})
			continue
		}
		runtime, err := m.loadOne(ctx, pkg, generation, snapshot.kinds)
		if err != nil {
			phase := "load"
			if _, isSetup := errors.AsType[*setupError](err); isSetup {
				phase = "setup"
			}
			snapshot.Diagnostics = append(snapshot.Diagnostics, Diagnostic{PluginID: pkg.Name, Phase: phase, Err: err})
			continue
		}
		snapshot.attach(runtime)
	}
	snapshot.register()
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

// Discover enumerates the loadable packages under a plugins root: every
// subdirectory with an src/<name>/init.lua entry is one package named after
// its directory. The sdk/ library root and directories without an entry file
// are skipped, so dropping a plugin into the root is enough. A missing root
// yields no packages.
func Discover(root string) ([]Package, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read plugins root %s: %w", root, err)
	}
	packages := make([]Package, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		entryFile := filepath.Join(root, entry.Name(), "src", entry.Name(), "init.lua")
		if _, err := os.Stat(entryFile); err != nil {
			continue
		}
		packages = append(packages, Package{Name: entry.Name(), Root: entry.Name()})
	}
	return packages, nil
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
	kinds []set,
) (*PluginRuntime, error) {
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
		return nil, err
	}
	env.Set("plugin_package_path", lug.String(sdkPackagePath(m.root)+pluginPackagePath(root)))
	env.Set("plugin_entry", lug.String(pkg.Name))
	rets, err := lug.DoString(env, `package.path = plugin_package_path
return require(plugin_entry)`)
	if err != nil {
		return nil, fmt.Errorf("require %q: %w", pkg.Name, err)
	}
	if len(rets) == 0 {
		return nil, fmt.Errorf("entry %q returned no module", pkg.Name)
	}
	module := rets[0].Table()
	if module == nil {
		return nil, fmt.Errorf("entry %q returned %s, want table", pkg.Name, rets[0].Type())
	}
	metadata, err := readMetadata(module, pkg.Name)
	if err != nil {
		return nil, fmt.Errorf("entry %q: %w", pkg.Name, err)
	}
	runtime.Metadata = metadata
	if err := runSetup(env, module, runtime, kinds); err != nil {
		return nil, &setupError{err: fmt.Errorf("entry %q setup: %w", pkg.Name, err)}
	}
	ok = true
	return runtime, nil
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
