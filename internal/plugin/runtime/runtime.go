package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pulseaiclub/lug"
)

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

type LoadSpec struct {
	Root        string
	SDKRoot     string
	PackageName string
	Generation  uint64
}

func Load(ctx context.Context, spec LoadSpec) (*PluginRuntime, *lug.Table, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	env := lug.New()
	env.SetContext(ctx)
	runtime := &PluginRuntime{Env: env, Generation: spec.Generation}
	ok := false
	defer func() {
		if !ok {
			_ = runtime.Close()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// Use the same entry as discovery, even if package.path contains a namesake.
	entry := filepath.Join(spec.Root, "src", spec.PackageName, "init.lua")
	env.Set("plugin_package_path", lug.String(sdkPackagePath(spec.SDKRoot)+pluginPackagePath(spec.Root)))
	env.Set("plugin_entry", lug.String(spec.PackageName))
	// Explicit package lists can still use a noncanonical entry on package.path.
	if _, err := os.Stat(entry); !os.IsNotExist(err) {
		env.Set("plugin_entry_path", lug.String(entry))
	}
	rets, err := lug.DoString(env, `package.path = plugin_package_path
if plugin_entry_path then
  local path = plugin_entry_path
  package.preload[plugin_entry] = function(...)
    return assert(loadfile(path))(...)
  end
end
return require(plugin_entry)`)
	if err != nil {
		return nil, nil, fmt.Errorf("require %q: %w", spec.PackageName, err)
	}
	if len(rets) == 0 {
		return nil, nil, fmt.Errorf("entry %q returned no module", spec.PackageName)
	}
	module := rets[0].Table()
	if module == nil {
		return nil, nil, fmt.Errorf("entry %q returned %s, want table", spec.PackageName, rets[0].Type())
	}
	metadata, err := readMetadata(module, spec.PackageName)
	if err != nil {
		return nil, nil, fmt.Errorf("entry %q: %w", spec.PackageName, err)
	}
	runtime.Metadata = metadata
	ok = true
	return runtime, module, nil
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

func Call(r *PluginRuntime, ctx context.Context, fn lug.Value, args ...lug.Value) ([]lug.Value, error) {
	return Locked(r, ctx, func(_ *lug.Env) ([]lug.Value, error) {
		return lug.CallErr(r.Env, fn, args...)
	})
}

func Locked(
	r *PluginRuntime,
	ctx context.Context,
	work func(*lug.Env) ([]lug.Value, error),
) (rets []lug.Value, err error) {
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
	return work(r.Env)
}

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
