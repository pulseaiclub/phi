package loader

import (
	"fmt"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/plugin/lua"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

// set is the type-erased view of a registry that the load loop drives without
// knowing which kinds of declarations exist.
type set interface {
	// bind publishes the kind on the plugin table under its name and returns both.
	bind(env *lug.Env, runtime *pluginruntime.PluginRuntime) (string, lug.Value)

	// begin/rollback bracket one plugin's setup: declarations collected by a
	// failed setup are rolled back so nothing leaks into the snapshot.
	begin()
	rollback()
	attach(runtime *pluginruntime.PluginRuntime)
	register(snapshot *Snapshot, bad map[*pluginruntime.PluginRuntime]bool)
	filter(bad map[*pluginruntime.PluginRuntime]bool)
}

// registry owns one kind of plugin declaration across the whole pipeline: plugin
// table binding during setup, per-runtime collection, snapshot exposure, and
// duplicate detection. Adding a kind is one entry in newSnapshot plus its parse
// function — nothing else in the package changes.
type registry[T any] struct {
	name string // plugin table key and private global suffix

	label string // duplicate diagnostics, e.g. "tool name"
	key   func(T) string
	parse func(table *lug.Table, runtime *pluginruntime.PluginRuntime) (T, error)

	values   []T
	runtimes []*pluginruntime.PluginRuntime
	pending  int // values collected since the last attach
	staged   int // values count when the current setup began
}

// begin marks the collection point before a plugin's setup runs.
func (r *registry[T]) begin() { r.staged = len(r.values) }

// rollback drops everything a failed setup collected; attach then adds nothing.
func (r *registry[T]) rollback() {
	clear(r.values[r.staged:])
	r.values = r.values[:r.staged]
	r.pending = 0
}

func newRegistry[T any](
	name, label string, key func(T) string, parse func(*lug.Table, *pluginruntime.PluginRuntime) (T, error),
) *registry[T] {
	return &registry[T]{name: name, label: label, key: key, parse: parse}
}

func (r *registry[T]) bind(env *lug.Env, runtime *pluginruntime.PluginRuntime) (string, lug.Value) {
	return r.name, lua.BindTemp(env, "__plugin_"+r.name, func(args ...lug.Value) (lug.Value, error) {
		if len(args) != 1 || args[0].Table() == nil {
			return lug.Nil, fmt.Errorf("plugin.%s expects one table", r.name)
		}
		item, err := r.parse(args[0].Table(), runtime)
		if err != nil {
			return lug.Nil, err
		}
		r.values = append(r.values, item)
		r.pending++
		return lug.Nil, nil
	})
}

func (r *registry[T]) attach(runtime *pluginruntime.PluginRuntime) {
	for range r.pending {
		r.runtimes = append(r.runtimes, runtime)
	}
	r.pending = 0
}

func (r *registry[T]) register(snapshot *Snapshot, bad map[*pluginruntime.PluginRuntime]bool) {
	first := make(map[string]int, len(r.values))
	var conflicts map[int][]int
	for i, value := range r.values {
		name := r.key(value)
		idx, exists := first[name]
		if !exists {
			first[name] = i
			continue
		}
		if conflicts == nil {
			conflicts = make(map[int][]int)
		}
		conflicts[idx] = append(conflicts[idx], i)
	}
	if len(conflicts) == 0 {
		return
	}
	for i := range r.values {
		duplicates := conflicts[i]
		if len(duplicates) == 0 {
			continue
		}
		name := r.key(r.values[i])
		appendDiagnostic := func(index int) {
			runtime := r.runtimes[index]
			bad[runtime] = true
			snapshot.Diagnostics = append(
				snapshot.Diagnostics,
				Diagnostic{
					PluginID: runtime.Metadata.ID,
					Phase:    "register",
					Err:      fmt.Errorf("duplicate %s %q", r.label, name),
				},
			)
		}
		appendDiagnostic(i)
		for _, duplicate := range duplicates {
			appendDiagnostic(duplicate)
		}
	}
}

func (r *registry[T]) filter(bad map[*pluginruntime.PluginRuntime]bool) {
	keptValues := make([]T, 0, len(r.values))
	keptRuntimes := make([]*pluginruntime.PluginRuntime, 0, len(r.runtimes))
	for i := range r.values {
		if !bad[r.runtimes[i]] {
			keptValues = append(keptValues, r.values[i])
			keptRuntimes = append(keptRuntimes, r.runtimes[i])
		}
	}
	r.values, r.runtimes = keptValues, keptRuntimes
}
