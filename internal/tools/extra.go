package tools

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// Extra tools are registered by external sources (Lua plugins) at startup and
// appended to every parent engine's tool list, mirroring the external model
// registry in internal/project/model. Children spawned via agent roles keep
// their spec tool list verbatim and never see extras.
var (
	extraMu    sync.RWMutex
	extraTools []tooldef.Tool
)

// RegisterExtraTools makes externally sourced tools available to parent
// engines. Atomic: any collision registers nothing. A tool shadowing a
// built-in is rejected so a plugin cannot silently replace core behavior.
func RegisterExtraTools(tools []tooldef.Tool) error {
	extraMu.Lock()
	defer extraMu.Unlock()
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		name := tool.Definition.Name
		if strings.TrimSpace(name) == "" {
			return errors.New("tool name is required")
		}
		if slices.ContainsFunc(builtinNames(), func(builtin string) bool {
			return strings.EqualFold(builtin, name)
		}) {
			return fmt.Errorf("tool %q shadows a built-in tool", name)
		}
		for _, existing := range extraTools {
			if strings.EqualFold(existing.Definition.Name, name) {
				return fmt.Errorf("tool %q is already registered", name)
			}
		}
		if seen[strings.ToLower(name)] {
			return fmt.Errorf("duplicate tool name %q", name)
		}
		seen[strings.ToLower(name)] = true
	}
	extraTools = append(extraTools, tools...)
	return nil
}

// ExtraTools returns the registered external tools in registration order.
func ExtraTools() []tooldef.Tool {
	extraMu.RLock()
	defer extraMu.RUnlock()
	return append([]tooldef.Tool(nil), extraTools...)
}

// ResetExtraTools clears registered external tools so a plugin reload
// re-registers from scratch. Tests use it to isolate the global registry.
func ResetExtraTools() {
	extraMu.Lock()
	defer extraMu.Unlock()
	extraTools = nil
}

// builtinNames caches the built-in tool names for shadowing checks.
var builtinNames = sync.OnceValue(func() []string {
	names := make([]string, 0, 8)
	for _, tool := range DefaultTools(nil) {
		names = append(names, tool.Definition.Name)
	}
	return names
})
