package model

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
)

// ChatClientFactory builds the ChatClient serving one registered model.
// defs and system are the tool schemas and system prompt of the engine being
// assembled, mirroring the standard client construction.
type ChatClientFactory func(defs []core.ToolDefinition, system string) llm.ChatClient

var (
	extraMu      sync.RWMutex
	extraModels  []core.ModelConfig
	extraClients map[string]ChatClientFactory
)

// RegisterModels makes externally sourced models (Lua plugins) selectable and
// resolvable by name. Atomic: any collision registers nothing, so one bad
// provider cannot leave a half-merged set behind. Call once at startup before
// config consumers run.
func RegisterModels(models []core.ModelConfig) error {
	extraMu.Lock()
	defer extraMu.Unlock()
	seen := make(map[string]bool, len(models))
	for _, m := range models {
		if strings.TrimSpace(m.Name) == "" {
			return errors.New("model name is required")
		}
		for _, p := range presets {
			if strings.EqualFold(p.Config.Name, m.Name) {
				return fmt.Errorf("model %q shadows built-in preset %q", m.Name, p.Config.Name)
			}
		}
		for _, e := range extraModels {
			if strings.EqualFold(e.Name, m.Name) {
				return fmt.Errorf("model %q is already registered", m.Name)
			}
		}
		if seen[strings.ToLower(m.Name)] {
			return fmt.Errorf("duplicate model name %q", m.Name)
		}
		seen[strings.ToLower(m.Name)] = true
	}
	extraModels = append(extraModels, models...)
	return nil
}

// ExtraModels returns the registered external models in registration order.
func ExtraModels() []core.ModelConfig {
	extraMu.RLock()
	defer extraMu.RUnlock()
	return append([]core.ModelConfig(nil), extraModels...)
}

// RegisterChatClient binds a chat client factory to a registered model name,
// so the engine streams that model through the plugin instead of a provider.
// Call after RegisterModels accepted the model; case-insensitive like Lookup.
func RegisterChatClient(name string, factory ChatClientFactory) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("model name is required")
	}
	if factory == nil {
		return fmt.Errorf("chat client factory for %q is required", name)
	}
	extraMu.Lock()
	defer extraMu.Unlock()
	if _, exists := extraClients[strings.ToLower(name)]; exists {
		return fmt.Errorf("chat client for model %q is already registered", name)
	}
	if extraClients == nil {
		extraClients = make(map[string]ChatClientFactory, 1)
	}
	extraClients[strings.ToLower(name)] = factory
	return nil
}

// ClientForConfig returns the factory registered for cfg.Name, if any. A
// registered factory replaces the standard provider client entirely.
func ClientForConfig(cfg core.ModelConfig) (ChatClientFactory, bool) {
	extraMu.RLock()
	defer extraMu.RUnlock()
	factory, ok := extraClients[strings.ToLower(cfg.Name)]
	return factory, ok
}

// ResetModels clears registered external models and chat clients so a plugin
// reload re-registers from scratch instead of colliding with the previous
// generation. Tests use it to isolate the global registry.
func ResetModels() {
	extraMu.Lock()
	defer extraMu.Unlock()
	extraModels = nil
	extraClients = nil
}

// lookupExtra matches registered external models by name, case-insensitively
// like the preset catalog.
func lookupExtra(name string) (Preset, bool) {
	extraMu.RLock()
	defer extraMu.RUnlock()
	for _, m := range extraModels {
		if strings.EqualFold(m.Name, name) {
			m.Name = name
			return Preset{Config: m}, true
		}
	}
	return Preset{}, false
}
