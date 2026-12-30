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
	if ctx == nil {
		ctx = context.Background()
	}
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
