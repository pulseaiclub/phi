package loader

import (
	"fmt"

	"github.com/pulseaiclub/phi/internal/plugin/kinds"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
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

// Snapshot is the result of one Load: live runtimes, what they declared, and
// diagnostics for everything that was dropped and why.
type Snapshot struct {
	Runtimes    []*pluginruntime.PluginRuntime
	Diagnostics []Diagnostic

	tools  *registry[tooldef.Tool]
	models *registry[kinds.ModelProvider]
	chats  *registry[kinds.ChatModel]

	kinds []set // tools, models, chats — same registries, type-erased for the load loop
}

// newSnapshot declares the registrable kinds. This is the only place a kind is
// listed.
func newSnapshot() *Snapshot {
	s := &Snapshot{}
	s.tools = newRegistry("tool", "tool name",
		func(tool tooldef.Tool) string { return tool.Definition.Name }, kinds.ParseTool)
	s.models = newRegistry("model", "provider id",
		func(provider kinds.ModelProvider) string { return provider.ID }, kinds.ParseModel)
	s.chats = newRegistry("chat", "chat model id",
		func(model kinds.ChatModel) string { return model.Config.Name }, kinds.ParseChat)
	s.kinds = []set{s.tools, s.models, s.chats}
	return s
}

// Tools returns the registered tools in load order.
func (s *Snapshot) Tools() []tooldef.Tool { return s.tools.values }

// Models returns the registered model providers in load order.
func (s *Snapshot) Models() []kinds.ModelProvider { return s.models.values }

// ChatModels returns the plugin-served streaming models in load order.
func (s *Snapshot) ChatModels() []kinds.ChatModel { return s.chats.values }

// attach records a loaded runtime and everything it declared during setup.
func (s *Snapshot) attach(runtime *pluginruntime.PluginRuntime) {
	s.Runtimes = append(s.Runtimes, runtime)
	for _, kind := range s.kinds {
		kind.attach(runtime)
	}
}

// register discards every plugin involved in a registration conflict: duplicate
// keys within a kind kill the whole runtime, mirroring the all-or-nothing rule
// for a failed setup.
func (s *Snapshot) register() {
	bad := make(map[*pluginruntime.PluginRuntime]bool)
	for _, kind := range s.kinds {
		kind.register(s, bad)
	}
	if len(bad) == 0 {
		return
	}
	for _, kind := range s.kinds {
		kind.filter(bad)
	}
	kept := make([]*pluginruntime.PluginRuntime, 0, len(s.Runtimes))
	for _, runtime := range s.Runtimes {
		if bad[runtime] {
			_ = runtime.Close()
		} else {
			kept = append(kept, runtime)
		}
	}
	s.Runtimes = kept
}
