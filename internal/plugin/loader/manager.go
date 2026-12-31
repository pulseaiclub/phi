package loader

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

// PluginManager loads plugin packages into generations: each Load replaces the
// previous generation of runtimes wholesale.
type PluginManager struct {
	root       string
	loadMu     sync.Mutex
	mu         sync.Mutex
	runtimes   []*pluginruntime.PluginRuntime
	generation uint64
}

func NewPluginManager(root string) *PluginManager { return &PluginManager{root: root} }

// Load validates the package list, replaces the previous generation, and loads
// each package. Packages that fail contribute diagnostics, never partial
// declarations; conflicting declarations drop the whole plugin.
func (m *PluginManager) Load(ctx context.Context, packages []discover.Package) (*Snapshot, error) {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	if err := discover.Validate(packages); err != nil {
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
	m.runtimes = append([]*pluginruntime.PluginRuntime(nil), snapshot.Runtimes...)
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

func (m *PluginManager) loadOne(
	ctx context.Context,
	pkg discover.Package,
	generation uint64,
	kinds []set,
) (*pluginruntime.PluginRuntime, error) {
	root := pkg.Root
	if !filepath.IsAbs(root) {
		root = filepath.Join(m.root, root)
	}
	runtime, module, err := pluginruntime.Load(ctx, pluginruntime.LoadSpec{
		Root:        root,
		SDKRoot:     m.root,
		PackageName: pkg.Name,
		Generation:  generation,
	})
	if err != nil {
		return nil, err
	}
	if err := runSetup(runtime.Env, module, runtime, kinds); err != nil {
		_ = runtime.Close()
		return nil, &setupError{err: fmt.Errorf("entry %q setup: %w", pkg.Name, err)}
	}
	return runtime, nil
}

func closeRuntimes(runtimes []*pluginruntime.PluginRuntime) error {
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

type setupError struct {
	err error
}

func (e *setupError) Error() string { return e.err.Error() }
func (e *setupError) Unwrap() error { return e.err }
