package plugin

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

type Package struct {
	Name string
	Root string
}

var packageNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

type Metadata struct {
	ID      string
	API     int
	Version string
}

type PluginRuntime struct {
	Metadata   Metadata
	Env        *lug.Env
	Generation uint64
	callbackMu sync.Mutex
	closeOnce  sync.Once
	closeErr   error
}

func (r *PluginRuntime) Close() error {
	r.closeOnce.Do(func() {
		r.callbackMu.Lock()
		defer r.callbackMu.Unlock()
		if r.Env != nil {
			r.closeErr = r.Env.Close()
		}
	})
	return r.closeErr
}

// call invokes fn under the runtime lock with ctx installed for the duration.
func (r *PluginRuntime) call(ctx context.Context, fn lug.Value, args ...lug.Value) ([]lug.Value, error) {
	return r.locked(ctx, func() ([]lug.Value, error) {
		return lug.CallErr(r.Env, fn, args...)
	})
}

// locked runs work with the runtime's callback lock held and the caller's
// context installed. Per-call Go callbacks (emit, ...) must be bound inside
// the same locked section as the call, or concurrent invocations could swap
// the bound globals under each other.
func (r *PluginRuntime) locked(ctx context.Context, work func() ([]lug.Value, error)) (rets []lug.Value, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.callbackMu.Lock()
	defer r.callbackMu.Unlock()
	if r.Env == nil || r.Env.Closed() {
		return nil, fmt.Errorf("plugin %q runtime is closed", r.Metadata.ID)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			rets = nil
			err = fmt.Errorf("plugin %q callback panic: %v", r.Metadata.ID, recovered)
		}
	}()
	previousContext := r.Env.SetContext(ctx)
	defer r.Env.SetContext(previousContext)
	return work()
}

func (r *PluginRuntime) invoke(ctx context.Context, fn, input lug.Value) (result tooldef.Result, err error) {
	rets, err := r.call(ctx, fn, input)
	if err != nil {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool: %w", r.Metadata.ID, err)
	}
	if len(rets) != 1 {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool must return exactly one value", r.Metadata.ID)
	}
	if text, ok := lug.AsString(rets[0]); ok {
		return tooldef.Result{Content: text}, nil
	}
	table := rets[0].Table()
	if table == nil {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool result must be a string or table", r.Metadata.ID)
	}
	content, ok := lug.AsString(table.Get(lug.String("content")))
	if !ok {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool result content must be a string", r.Metadata.ID)
	}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || name != "content" {
			return tooldef.Result{}, fmt.Errorf("plugin %q tool result has unknown field %q", r.Metadata.ID, name)
		}
	}
	return tooldef.Result{Content: content}, nil
}

type setupError struct {
	err error
}

func (e *setupError) Error() string { return e.err.Error() }
func (e *setupError) Unwrap() error { return e.err }

func pluginPackagePath(root string) string {
	return strings.Join(
		[]string{
			filepath.Join(root, "src", "?.lua"),
			filepath.Join(root, "src", "?", "init.lua"),
			filepath.Join(root, "?.lua"),
			filepath.Join(root, "?", "init.lua"),
		},
		";",
	)
}

// sdkPackagePath extends every plugin's package.path with the shared SDK under
// the manager root so plugins can require("plugin"). Appended last: a package
// shipping its own plugin module overrides the shared SDK. Entries pointing at
// a missing directory are simply skipped by require.
func sdkPackagePath(root string) string {
	return filepath.Join(root, "sdk", "src", "?.lua") + ";" +
		filepath.Join(root, "sdk", "src", "?", "init.lua") + ";"
}

func readMetadata(module *lug.Table, packageName string) (Metadata, error) {
	id, ok := lug.AsString(module.Get(lug.String("id")))
	if !ok || id == "" {
		return Metadata{}, fmt.Errorf("metadata field %q must be a non-empty string", "id")
	}
	if id != packageName {
		return Metadata{}, fmt.Errorf("metadata id %q does not match package name %q", id, packageName)
	}
	apiValue := module.Get(lug.String("api"))
	api, ok := lug.AsInt(apiValue)
	if apiValue.Type() != "number" || !ok || api <= 0 {
		return Metadata{}, fmt.Errorf("metadata field %q must be a positive integer", "api")
	}
	if api != 1 {
		return Metadata{}, fmt.Errorf("metadata api %d does not match supported api 1", api)
	}
	versionValue := module.Get(lug.String("version"))
	version := ""
	if !versionValue.IsNil() {
		var versionOK bool
		version, versionOK = lug.AsString(versionValue)
		if !versionOK {
			return Metadata{}, fmt.Errorf("metadata field %q must be a string when present", "version")
		}
	}
	return Metadata{ID: id, API: int(api), Version: version}, nil
}
