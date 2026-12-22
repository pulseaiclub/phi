// Package lua runs model-only Lua extensions in lug.
//
// Lua calls are synchronous: a stream handler runs on the goroutine that
// consumes it, and one environment serves one call at a time. Cancellation
// reaches a running handler through phi.sse and emit; a handler stuck in a
// pure Lua loop cannot be interrupted.
package lua

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/pulseaiclub/lug"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

var errClosed = errors.New("extension runtime is closed")

type modelEntry struct {
	model  ext.Model
	stream lug.Value
}

// Runtime is one confined Lua environment. Env is single-goroutine: the run
// token serializes every entry into Lua, while model registrations stay
// readable from other goroutines.
type Runtime struct {
	name   string
	env    *lug.Env
	run    chan struct{}
	ctx    context.Context
	cancel context.CancelFunc

	closeOnce sync.Once
	closed    atomic.Bool
	callCtx   context.Context // context of the running call; guarded by the run token

	modelsMu sync.RWMutex
	models   map[string]modelEntry
}

// Start compiles and evaluates a model extension.
func Start(ctx context.Context, discovered loader.Extension) (*Runtime, error) {
	name := discovered.Manifest.Name
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("extension %q: load: %w", name, err)
	}
	path, err := entryPath(discovered)
	if err != nil {
		return nil, fmt.Errorf("extension %q: %w", name, err)
	}
	script, err := lug.CompileFile(path)
	if err != nil {
		return nil, fmt.Errorf("extension %q: %w", name, err)
	}
	runtimeCtx, runtimeCancel := context.WithCancel(context.Background())
	r := &Runtime{
		name:   name,
		env:    lug.New(),
		run:    make(chan struct{}, 1),
		ctx:    runtimeCtx,
		cancel: runtimeCancel,
		models: make(map[string]modelEntry),
	}
	r.bindBridge()
	if err := r.withCall(runtimeCtx, func() error {
		_, err := script.Run(r.env)
		return err
	}); err != nil {
		runtimeCancel()
		return nil, fmt.Errorf("extension %q: %w", name, err)
	}
	if r.Closed() {
		return nil, fmt.Errorf("extension %q: %w", name, errClosed)
	}
	return r, nil
}

func entryPath(discovered loader.Extension) (string, error) {
	entry := discovered.Manifest.Entry
	if filepath.IsAbs(entry) {
		return "", fmt.Errorf("entry %q must be relative to the extension directory", entry)
	}
	root, err := filepath.EvalSymlinks(discovered.Path)
	if err != nil {
		return "", fmt.Errorf("resolve extension directory: %w", err)
	}
	path := filepath.Join(root, filepath.Clean(entry))
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("entry %q escapes the extension directory", entry)
	}
	return path, nil
}

// withCall runs fn with the Lua environment locked and its context visible to
// bridge bindings. Env is single-goroutine, so every entry takes the run token.
func (r *Runtime) withCall(ctx context.Context, fn func() error) error {
	select {
	case r.run <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-r.ctx.Done():
		return errClosed
	}
	defer func() { <-r.run }()
	previous := r.callCtx
	r.callCtx = ctx
	defer func() { r.callCtx = previous }()
	return fn()
}

// Models returns registration metadata in deterministic name order.
func (r *Runtime) Models() []ext.Model {
	r.modelsMu.RLock()
	defer r.modelsMu.RUnlock()
	out := make([]ext.Model, 0, len(r.models))
	for _, entry := range r.models {
		out = append(out, entry.model)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Close stops accepting work and cancels active phi.sse requests and emits.
// It does not wait for a running Lua call, which cannot be interrupted.
func (r *Runtime) Close() {
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		r.closed.Store(true)
		r.cancel()
	})
}

func (r *Runtime) Closed() bool { return r == nil || r.closed.Load() }
