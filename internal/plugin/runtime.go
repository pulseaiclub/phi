package plugin

import (
	"context"
	"errors"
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

func (r *PluginRuntime) invoke(ctx context.Context, fn, input lug.Value) (result tooldef.Result, err error) {
	if err := ctx.Err(); err != nil {
		return tooldef.Result{}, err
	}
	r.callbackMu.Lock()
	defer r.callbackMu.Unlock()
	if r.Env == nil || r.Env.Closed() {
		return tooldef.Result{}, fmt.Errorf("plugin %q runtime is closed", r.Metadata.ID)
	}
	if err := ctx.Err(); err != nil {
		return tooldef.Result{}, err
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			result = tooldef.Result{}
			err = fmt.Errorf("plugin %q tool panic: %v", r.Metadata.ID, recovered)
		}
	}()
	previousContext := r.Env.SetContext(ctx)
	defer r.Env.SetContext(previousContext)
	rets, err := lug.CallErr(r.Env, fn, input)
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

func setupTools(env *lug.Env, module *lug.Table, runtime *PluginRuntime) ([]tooldef.Tool, error) {
	setup := module.Get(lug.String("setup"))
	if setup.IsNil() {
		return nil, nil
	}
	if setup.Type() != "function" {
		return nil, errors.New("setup must be a function")
	}
	pending := make([]pendingTool, 0)
	lug.Bind(env, "__phi_tool", func(args ...lug.Value) (lug.Value, error) {
		if len(args) != 1 || args[0].Table() == nil {
			return lug.Nil, errors.New("host.tool expects one table")
		}
		tool, err := parseTool(args[0].Table())
		if err != nil {
			return lug.Nil, err
		}
		pending = append(pending, tool)
		return lug.Nil, nil
	})
	toolFn := env.Get("__phi_tool")
	env.Set("__phi_tool", lug.Nil)
	host := lug.NewTableCap(0, 2)
	host.Set(lug.String("tool"), toolFn)
	host.Set(lug.String("schema"), lug.TableVal(makeSchemaAPI(env)))
	if _, err := lug.CallErr(env, setup, lug.TableVal(host)); err != nil {
		return nil, err
	}
	tools := make([]tooldef.Tool, len(pending))
	for i, tool := range pending {
		tools[i] = tool.tool(runtime)
	}
	return tools, nil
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
