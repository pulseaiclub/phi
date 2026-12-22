package overlays

import (
	"slices"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/ask"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

type overlayComposer interface {
	HideCompleters()
	HidePalette()
	FocusChat()
}

// ShellHooks is the editor surface overlays drive: keyboard focus back to the
// shell, full-screen panes out of the way, the active model name, and the error
// dialog's Retry/Copy side effects. *editor.Editor implements it; overlay
// callbacks stay one aggregate instead of loose funcs.
type ShellHooks interface {
	FocusEditor()
	// CloseFullScreen drops a full-screen viewer so the dialog is visible and
	// keyable: a modal replaces the composer slot, not a hidden layer.
	CloseFullScreen()
	ModelName() string
	ResolveErrorReply(reply controller.ErrorReply, text string)
}

// Overlays owns model-pick and loop-error UI that replaces the composer slot.
type Overlays struct {
	theme     components.Theme
	err       *ask.Dialog
	modelPick *ask.Dialog
	models    []string
	activity  *controller.ActivityHandler
	composer  overlayComposer
	hooks     ShellHooks
}

// NewOverlays builds overlay state handlers. models is the same switchable set
// the settings palette uses.
func NewOverlays(
	theme components.Theme,
	activity *controller.ActivityHandler,
	composer overlayComposer,
	hooks ShellHooks,
	models []string,
) *Overlays {
	return &Overlays{
		theme:    theme,
		activity: activity,
		composer: composer,
		hooks:    hooks,
		models:   slices.Clone(models),
	}
}

// SetTheme updates overlay chrome styling.
func (o *Overlays) SetTheme(th components.Theme) {
	o.theme = th
}

// Active reports whether a modal overlay is showing.
func (o *Overlays) Active() bool {
	return o.err != nil || o.modelPick != nil
}

// BlocksSessionSwitch reports modal blockers independent of activity.
func (o *Overlays) BlocksSessionSwitch() bool { return o.err != nil || o.modelPick != nil }

// Apply routes overlay bus messages by Kind.
func (o *Overlays) Apply(msg controller.OverlayMsg) {
	switch msg.Kind {
	case controller.OverlayErrorAsk:
		o.beginErrorAsk(msg)
	case controller.OverlayErrorDismiss:
		o.dismissError()
	}
}

// ClearActivityIf expires an activity without disturbing other overlays.
func (o *Overlays) ClearActivityIf(a controller.Activity) {
	if o.activity.Current == a {
		o.activity.Apply(controller.ActivityIdle)
	}
}

// HandleKey routes keys in the same priority order as DrawBottom.
func (o *Overlays) HandleKey(ctx *components.EventContext, e xui.KeyEvent) bool {
	return o.handleModelPickKey(ctx, e) || o.handleErrorKey(ctx, e)
}

// claimShell hides composer popups and any full-screen pane, then moves the
// keyboard to the editor, so the dialog is the only thing drawing and taking
// input. Without this a pane keeps eating keys, and an input dialog could be
// answered empty while its field never receives a paste.
func (o *Overlays) claimShell() {
	if o.composer != nil {
		o.composer.HideCompleters()
		o.composer.HidePalette()
	}
	if o.hooks != nil {
		o.hooks.CloseFullScreen()
		o.hooks.FocusEditor()
	}
}

// HandlePaste keeps clipboard contents out of the hidden chat draft.
func (o *Overlays) HandlePaste(ctx *components.EventContext, _ xui.PasteEvent) bool {
	if !o.Active() {
		return false
	}
	ctx.ConsumeAndRedraw()
	return true
}

// Cancel resolves pending dialogs with empty replies so waiting callers resume.
func (o *Overlays) Cancel() { o.resolveError(controller.ErrorReply{}) }

// PreferredBottomHeight estimates rows for the bottom overlay or composer slot.
func (o *Overlays) PreferredBottomHeight(width int, method xui.WidthMethod) (height int, overlay bool) {
	if o.modelPick != nil {
		return o.modelPick.PreferredHeight(width, method), true
	}
	if o.err != nil {
		return o.err.PreferredHeight(width, method), true
	}
	return 0, false
}

// DrawBottom renders the overlay panel when active.
func (o *Overlays) DrawBottom(ctx components.DrawContext, width, height int) (components.Surface, bool) {
	if o.modelPick != nil {
		return o.modelPick.Draw(o.theme, chrome.DecisionPrimary(o.theme), width, height, ctx.Method), true
	}
	if o.err != nil {
		return o.err.Draw(o.theme, o.theme.Destructive, width, height, ctx.Method), true
	}
	return components.Surface{}, false
}
