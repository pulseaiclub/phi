package plugin

import (
	"fmt"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// Diagnostic explains why a plugin or one of its declarations was dropped.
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

// set is the type-erased view of a registry that the load loop drives without
// knowing which kinds of declarations exist.
type set interface {
	// bind publishes the kind on the plugin table under its name and returns both.
	bind(env *lug.Env, runtime *PluginRuntime) (string, lug.Value)

	// begin/rollback bracket one plugin's setup: declarations collected by a
	// failed setup are rolled back so nothing leaks into the snapshot.
	begin()
	rollback()
	attach(runtime *PluginRuntime)
	register(snapshot *Snapshot, bad map[*PluginRuntime]bool)
	filter(bad map[*PluginRuntime]bool)
}

// registry owns one kind of plugin declaration across the whole pipeline: plugin
// table binding during setup, per-runtime collection, snapshot exposure, and
// duplicate detection. Adding a kind is one entry in newSnapshot plus its parse
// function — nothing else in the package changes.
type registry[T any] struct {
	name string // plugin table key and private global suffix

	label string // duplicate diagnostics, e.g. "tool name"
	key   func(T) string
	parse func(table *lug.Table, runtime *PluginRuntime) (T, error)

	values   []T
	runtimes []*PluginRuntime
	pending  int // values collected since the last attach
	staged   int // values count when the current setup began
}

// begin marks the collection point before a plugin's setup runs.
func (r *registry[T]) begin() { r.staged = len(r.values) }

// rollback drops everything a failed setup collected; attach then adds nothing.
func (r *registry[T]) rollback() {
	r.values = r.values[:r.staged]
	r.pending = 0
}

func newRegistry[T any](
	name, label string, key func(T) string, parse func(*lug.Table, *PluginRuntime) (T, error),
) *registry[T] {
	return &registry[T]{name: name, label: label, key: key, parse: parse}
}

func (r *registry[T]) bind(env *lug.Env, runtime *PluginRuntime) (string, lug.Value) {
	return r.name, bindTemp(env, "__plugin_"+r.name, func(args ...lug.Value) (lug.Value, error) {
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

func (r *registry[T]) attach(runtime *PluginRuntime) {
	for range r.pending {
		r.runtimes = append(r.runtimes, runtime)
	}
	r.pending = 0
}

func (r *registry[T]) register(snapshot *Snapshot, bad map[*PluginRuntime]bool) {
	seen := make(map[string][]int, len(r.values))
	for i := range r.values {
		seen[r.key(r.values[i])] = append(seen[r.key(r.values[i])], i)
	}
	for i := range r.values {
		indices := seen[r.key(r.values[i])]
		if len(indices) < 2 || indices[0] != i {
			continue
		}
		for _, duplicate := range indices {
			runtime := r.runtimes[duplicate]
			bad[runtime] = true
			snapshot.Diagnostics = append(
				snapshot.Diagnostics,
				Diagnostic{
					PluginID: runtime.Metadata.ID,
					Phase:    "register",
					Err:      fmt.Errorf("duplicate %s %q", r.label, r.key(r.values[i])),
				},
			)
		}
	}
}

func (r *registry[T]) filter(bad map[*PluginRuntime]bool) {
	keptValues := make([]T, 0, len(r.values))
	keptRuntimes := make([]*PluginRuntime, 0, len(r.runtimes))
	for i := range r.values {
		if !bad[r.runtimes[i]] {
			keptValues = append(keptValues, r.values[i])
			keptRuntimes = append(keptRuntimes, r.runtimes[i])
		}
	}
	r.values, r.runtimes = keptValues, keptRuntimes
}

// Snapshot is the result of one Load: live runtimes, what they declared, and
// diagnostics for everything that was dropped and why.
type Snapshot struct {
	Runtimes    []*PluginRuntime
	Diagnostics []Diagnostic

	tools  *registry[tooldef.Tool]
	models *registry[ModelProvider]
	chats  *registry[ChatModel]

	kinds []set // tools, models, chats — same registries, type-erased for the load loop
}

// newSnapshot declares the registrable kinds. This is the only place a kind is
// listed.
func newSnapshot() *Snapshot {
	s := &Snapshot{}
	s.tools = newRegistry("tool", "tool name",
		func(tool tooldef.Tool) string { return tool.Definition.Name }, parseTool)
	s.models = newRegistry("model", "provider id",
		func(provider ModelProvider) string { return provider.ID }, parseModel)
	s.chats = newRegistry("chat", "chat model id",
		func(model ChatModel) string { return model.Config.Name }, parseChat)
	s.kinds = []set{s.tools, s.models, s.chats}
	return s
}

// Tools returns the registered tools in load order.
func (s *Snapshot) Tools() []tooldef.Tool { return s.tools.values }

// Models returns the registered model providers in load order.
func (s *Snapshot) Models() []ModelProvider { return s.models.values }

// ChatModels returns the plugin-served streaming models in load order.
func (s *Snapshot) ChatModels() []ChatModel { return s.chats.values }

// attach records a loaded runtime and everything it declared during setup.
func (s *Snapshot) attach(runtime *PluginRuntime) {
	s.Runtimes = append(s.Runtimes, runtime)
	for _, kind := range s.kinds {
		kind.attach(runtime)
	}
}

// register discards every plugin involved in a registration conflict: duplicate
// keys within a kind kill the whole runtime, mirroring the all-or-nothing rule
// for a failed setup.
func (s *Snapshot) register() {
	bad := make(map[*PluginRuntime]bool)
	for _, kind := range s.kinds {
		kind.register(s, bad)
	}
	if len(bad) == 0 {
		return
	}
	for _, kind := range s.kinds {
		kind.filter(bad)
	}
	kept := make([]*PluginRuntime, 0, len(s.Runtimes))
	for _, runtime := range s.Runtimes {
		if bad[runtime] {
			_ = runtime.Close()
		} else {
			kept = append(kept, runtime)
		}
	}
	s.Runtimes = kept
}
