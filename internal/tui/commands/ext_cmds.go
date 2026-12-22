package commands

import (
	"fmt"
	"time"

	"github.com/pulseaiclub/phi/internal/extension/loader"

	"github.com/pulseaiclub/phi/internal/components/palette"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// extComposer updates the palette command list.
type extComposer interface {
	SetPaletteCommands([]palette.PaletteCommand)
	// PushPalette opens a nested page. The extensions row owns a submenu, and
	// the composer is the only holder of a live palette, so the target comes
	// from it rather than from a callback parked on commands.Context.
	PushPalette(title string, cmds []palette.PaletteCommand)
}

// ExtCommands owns the extension management palette.
type ExtCommands struct {
	Registry   *CommandRegistry
	Ctrl       *controller.EngineController
	Composer   extComposer
	Bus        *controller.Bus
	CommandCtx Context
}

// Sync refreshes the management palette. Model-only extensions register no
// slash commands.
func (h *ExtCommands) Sync() { h.RefreshPalette() }

// RefreshPalette rebuilds commands from live settings without resyncing extensions.
func (h *ExtCommands) RefreshPalette() {
	h.Composer.SetPaletteCommands(h.Registry.BuildPalette(h.CommandCtx))
}

// Register wires the extensions palette command (list / reload).
func (h *ExtCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name: "extensions",
		Build: func(Context) palette.PaletteCommand {
			return h.buildExtensionsPalette(h.pushSubmenu())
		},
	})
}

// pushSubmenu is the palette nesting target, or nil when the shell has no
// composer (partial test wiring) and there is nowhere to open a page.
func (h *ExtCommands) pushSubmenu() func(string, []palette.PaletteCommand) {
	if h.Composer == nil {
		return nil
	}
	return h.Composer.PushPalette
}

// Reload rescans extensions and refreshes the slash/palette surface.
func (h *ExtCommands) Reload() {
	n, warns, err := h.Ctrl.ReloadExtensions()
	if err != nil {
		publishToast(h.Bus, "Extensions reload: "+err.Error(), toast.ToastError, 3*time.Second)
		return
	}
	h.Sync()
	if len(warns) > 0 {
		h.Bus.Publish(controller.ToastMsg{
			Message: fmt.Sprintf(
				"Extensions: reloaded %d (%d warning(s)) — %s",
				n, len(warns), warns[0].String(),
			),
			Kind:     toast.ToastWarning,
			Duration: 8 * time.Second,
		})
		return
	}
	h.Bus.Publish(controller.ToastMsg{
		Message:  fmt.Sprintf("Extensions: reloaded %d", n),
		Kind:     toast.ToastSuccess,
		Duration: 2 * time.Second,
	})
}

// ReloadOne hot-reloads a single extension by name.
func (h *ExtCommands) ReloadOne(name string) {
	if err := h.Ctrl.ReloadExtension(name); err != nil {
		publishToast(h.Bus, "Failed to reload "+name+": "+err.Error(), toast.ToastError, 3*time.Second)
		return
	}
	h.Sync()
	publishToast(h.Bus, "Reloaded extension: "+name, toast.ToastSuccess, 2*time.Second)
}

// UnloadOne unloads a single extension by name.
func (h *ExtCommands) UnloadOne(name string) {
	if err := h.Ctrl.UnloadExtension(name); err != nil {
		publishToast(h.Bus, "Failed to unload "+name+": "+err.Error(), toast.ToastError, 3*time.Second)
		return
	}
	h.Sync()
	publishToast(h.Bus, "Unloaded extension: "+name, toast.ToastSuccess, 2*time.Second)
}

// ListStates returns extension names with their current states.
func (h *ExtCommands) ListStates() map[string]string {
	states := h.Ctrl.ListExtensionStates()
	result := make(map[string]string, len(states))
	for name, state := range states {
		result[name] = state.String()
	}
	return result
}

func (h *ExtCommands) buildExtensionsPalette(
	push func(string, []palette.PaletteCommand),
) palette.PaletteCommand {
	return ExtensionsPalette(h.buildExtensionList, h.Reload, push)
}

// ExtensionsPalette builds the "extensions" palette row from its actions, which
// keeps the row testable without a controller.
func ExtensionsPalette(
	list func() []palette.PaletteCommand,
	reload func(),
	push func(string, []palette.PaletteCommand),
) palette.PaletteCommand {
	return palette.PaletteCommand{
		ID:           "extensions",
		Noun:         "extensions",
		Verb:         "manage",
		Description:  "List or reload extensions",
		Keywords:     []string{"extension", "plugin", "lua", "model", "reload", "list"},
		SubmenuTitle: "Extensions",
		Submenu: []palette.PaletteCommand{
			{
				ID:       "extensions-list",
				Verb:     "list",
				Keywords: []string{"show", "status", "loaded"},
				Run: func() {
					cmds := list()
					if push != nil {
						push("Extensions", cmds)
					}
				},
			},
			{
				ID:       "extensions-reload",
				Verb:     "reload all",
				Keywords: []string{"refresh", "rescan", "discover"},
				Run:      reload,
			},
		},
	}
}

func (h *ExtCommands) buildExtensionList() []palette.PaletteCommand {
	found, warns, err := h.Ctrl.ListExtensions()
	states := h.ListStates()

	if err != nil {
		return []palette.PaletteCommand{{
			ID:       "extensions-list-err",
			Verb:     "error: " + err.Error(),
			Disabled: true,
		}}
	}

	if len(found) == 0 && len(warns) == 0 {
		return []palette.PaletteCommand{{
			ID:       "extensions-list-empty",
			Verb:     "No extensions found",
			Disabled: true,
		}}
	}

	out := make([]palette.PaletteCommand, 0, len(found)+len(warns))

	// List extensions with state and actions
	for _, d := range found {
		state := "unknown"
		if s, ok := states[d.Manifest.Name]; ok {
			state = s
		}

		verb := fmt.Sprintf("%s [%s]", loader.FormatExtension(d), state)
		if d.Manifest.Enabled != nil && !*d.Manifest.Enabled {
			verb += " (disabled)"
		}

		extCmd := palette.PaletteCommand{
			ID:           "ext-" + d.ID,
			Verb:         verb,
			Keywords:     []string{d.ID, d.Source, state},
			SubmenuTitle: d.Manifest.Name,
			Submenu: []palette.PaletteCommand{
				{
					ID:       fmt.Sprintf("ext-%s-reload", d.ID),
					Verb:     "reload",
					Keywords: []string{"hot", "swap", "restart"},
					Run: func() {
						name := d.Manifest.Name
						h.ReloadOne(name)
					},
				},
				{
					ID:       fmt.Sprintf("ext-%s-unload", d.ID),
					Verb:     "unload",
					Keywords: []string{"stop", "remove", "disable"},
					Run: func() {
						name := d.Manifest.Name
						h.UnloadOne(name)
					},
				},
			},
		}
		out = append(out, extCmd)
	}

	// Add warnings
	for i, w := range warns {
		out = append(out, palette.PaletteCommand{
			ID:       fmt.Sprintf("extensions-warn-%d", i),
			Verb:     "warn: " + w.String(),
			Keywords: []string{"warning", "error"},
			Disabled: true,
		})
	}

	return out
}
