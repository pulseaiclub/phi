// Package core aggregates model-only Lua extensions.
package core

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"sort"
	"sync"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/lua"
)

// FiberState is the lifecycle state shown by the extensions palette.
type FiberState uint8

const (
	FiberPending FiberState = iota
	FiberLoading
	FiberActive
	FiberFailed
	FiberDisposed
)

func (s FiberState) String() string {
	switch s {
	case FiberPending:
		return "pending"
	case FiberLoading:
		return "loading"
	case FiberActive:
		return "active"
	case FiberFailed:
		return "failed"
	case FiberDisposed:
		return "disposed"
	default:
		return "unknown"
	}
}

type fiber struct {
	extension loader.Extension
	runtime   *lua.Runtime
	state     FiberState
	loadErr   error // set when the entry failed to compile or initialize
}

// Runner owns loaded Lua runtimes and their model routes.
type Runner struct {
	opMu     sync.Mutex
	mu       sync.RWMutex
	fibers   map[string]*fiber
	onChange func()
}

func NewRunner() *Runner { return &Runner{fibers: make(map[string]*fiber)} }

func NewRunnerWithHost(onChange func()) *Runner {
	r := NewRunner()
	r.onChange = onChange
	return r
}

// AddInitial adds a successfully started runtime without notifying the host.
func (r *Runner) AddInitial(discovered loader.Extension, runtime *lua.Runtime) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fibers[discovered.Manifest.Name] = &fiber{extension: discovered, runtime: runtime, state: FiberActive}
}

// AddFailed records an extension whose entry failed to load, so the palette can
// show it as failed with its reason instead of listing it as unknown.
func (r *Runner) AddFailed(discovered loader.Extension, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fibers[discovered.Manifest.Name] = &fiber{
		extension: discovered,
		state:     FiberFailed,
		loadErr:   err,
	}
}

// Failures returns the load error of every failed extension in name order.
func (r *Runner) Failures() []loader.Warning {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.fibers))
	for name := range r.fibers {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []loader.Warning
	for _, name := range names {
		f := r.fibers[name]
		if f.loadErr == nil {
			continue
		}
		out = append(out, loader.Warning{Path: f.extension.Path, Message: f.loadErr.Error()})
	}
	return out
}

func (r *Runner) notifyChange() {
	if r != nil && r.onChange != nil {
		r.onChange()
	}
}

func (r *Runner) Loaded() []loader.Extension {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]loader.Extension, 0, len(r.fibers))
	for _, f := range r.fibers {
		if f.state != FiberActive {
			continue
		}
		out = append(out, f.extension)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Runner) ListExtensions() map[string]FiberState {
	out := make(map[string]FiberState)
	if r == nil {
		return out
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, f := range r.fibers {
		state := f.state
		if state == FiberActive && (f.runtime == nil || f.runtime.Closed()) {
			state = FiberFailed
		}
		out[name] = state
	}
	return out
}

func (r *Runner) Close() {
	if r == nil {
		return
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	r.mu.Lock()
	fibers := r.fibers
	r.fibers = nil
	r.mu.Unlock()
	for _, f := range fibers {
		f.runtime.Close()
		f.state = FiberDisposed
	}
}

func (r *Runner) LoadExtension(ctx context.Context, discovered loader.Extension) error {
	if r == nil {
		return errors.New("extension: runner is closed")
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	name := discovered.Manifest.Name
	r.mu.Lock()
	if r.fibers == nil {
		r.mu.Unlock()
		return errors.New("extension: runner is closed")
	}
	if _, exists := r.fibers[name]; exists {
		r.mu.Unlock()
		return fmt.Errorf("extension %q already loaded", name)
	}
	r.fibers[name] = &fiber{extension: discovered, state: FiberLoading}
	r.mu.Unlock()
	runtime, err := lua.Start(ctx, discovered)
	if err != nil {
		r.mu.Lock()
		delete(r.fibers, name)
		r.mu.Unlock()
		return err
	}
	r.mu.Lock()
	r.fibers[name] = &fiber{extension: discovered, runtime: runtime, state: FiberActive}
	r.mu.Unlock()
	r.notifyChange()
	return nil
}

func (r *Runner) UnloadExtension(name string) error {
	if r == nil {
		return fmt.Errorf("extension %q not found", name)
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	r.mu.Lock()
	f, ok := r.fibers[name]
	if ok {
		delete(r.fibers, name)
	}
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("extension %q not found", name)
	}
	f.runtime.Close()
	f.state = FiberDisposed
	r.notifyChange()
	return nil
}

// ReloadExtension builds a replacement before closing the old runtime. A
// compile or initialization failure leaves the old models available.
func (r *Runner) ReloadExtension(name string) error {
	if r == nil {
		return fmt.Errorf("extension %q not found", name)
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	r.mu.RLock()
	f := r.fibers[name]
	r.mu.RUnlock()
	if f == nil {
		return fmt.Errorf("extension %q not found", name)
	}
	replacement, err := lua.Start(context.Background(), f.extension)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.fibers[name] = &fiber{extension: f.extension, runtime: replacement, state: FiberActive}
	r.mu.Unlock()
	if f.runtime != nil {
		f.runtime.Close()
	}
	r.notifyChange()
	return nil
}

// ModelRoute is a model registration and the extension that owns it.
type ModelRoute struct {
	Ext string
	Reg ext.Model
}

func (r ModelRoute) ExtConn() bool { return r.Reg.Conn == ext.ConnExt }

func (r *Runner) ExtensionModels() []ModelRoute {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.fibers))
	for name := range r.fibers {
		names = append(names, name)
	}
	sort.Strings(names)
	seen := make(map[string]bool)
	var routes []ModelRoute
	for _, name := range names {
		runtime := r.fibers[name].runtime
		if runtime == nil {
			continue
		}
		for _, model := range runtime.Models() {
			if seen[model.Name] {
				continue
			}
			seen[model.Name] = true
			routes = append(routes, ModelRoute{Ext: name, Reg: model})
		}
	}
	return routes
}

func (r *Runner) LookupModel(name string) (ModelRoute, bool) {
	for _, route := range r.ExtensionModels() {
		if route.Reg.Name == name {
			return route, true
		}
	}
	return ModelRoute{}, false
}

func (r *Runner) ModelStream(
	ctx context.Context,
	route ModelRoute,
	req ext.ModelInvoke,
) (iter.Seq2[ext.ModelStreamEvent, error], error) {
	if r == nil {
		return nil, errors.New("extension: no runner")
	}
	if !route.ExtConn() {
		return nil, fmt.Errorf("model %q is not extension-served", route.Reg.Name)
	}
	r.mu.RLock()
	f := r.fibers[route.Ext]
	r.mu.RUnlock()
	if f == nil || f.runtime == nil || f.runtime.Closed() {
		return nil, fmt.Errorf("extension %q is not running", route.Ext)
	}
	return f.runtime.StreamModel(ctx, req), nil
}
