package overlays

import (
	"slices"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/ask"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// errorChoice pairs a dialog row with what committing it means. Keeping the
// reply beside the row avoids sniffing display hotkeys back into behavior.
type errorChoice struct {
	option      ask.Option
	reply       controller.ErrorReply
	switchModel bool
}

var (
	singleModelChoices = []errorChoice{
		{option: ask.Option{Label: "Retry", Keys: "r"}, reply: controller.ErrorReply{Retry: true}},
		{option: ask.Option{Label: "Copy to Clipboard", Keys: "cy"}, reply: controller.ErrorReply{Copy: true}},
		{option: ask.Option{Label: "Dismiss", Keys: "dn"}},
	}
	multiModelChoices = slices.Insert(
		slices.Clone(singleModelChoices),
		1,
		errorChoice{option: ask.Option{Label: "Switch model & retry", Keys: "m"}, switchModel: true},
	)
	singleModelOptions = choiceOptions(singleModelChoices)
	multiModelOptions  = choiceOptions(multiModelChoices)
)

func choiceOptions(choices []errorChoice) []ask.Option {
	opts := make([]ask.Option, len(choices))
	for i, c := range choices {
		opts[i] = c.option
	}
	return opts
}

func (o *Overlays) errorChoices() []errorChoice {
	if len(o.models) >= 2 {
		return multiModelChoices
	}
	return singleModelChoices
}

func (o *Overlays) beginErrorAsk(msg controller.OverlayMsg) {
	// The error dialog replaces every other modal: pending extension asks get
	// an empty reply, and a stale error (or its model picker) resolves as dismissed.
	o.cancelExtDialogs()
	o.resolveError(controller.ErrorReply{})
	if o.composer != nil {
		o.composer.HideCompleters()
		o.composer.HidePalette()
	}
	opts := singleModelOptions
	if len(o.models) >= 2 {
		opts = multiModelOptions
	}
	o.err = &ask.Dialog{
		Title:   "Error",
		Message: msg.ErrorText,
		Hint:    chrome.AskHint("↑↓ move", "select", "dismiss"),
		Options: opts,
	}
	// The turn is over — this dialog is the aftermath, not an in-flight ask.
	o.activity.Apply(controller.ActivityIdle)
	if o.hooks != nil {
		o.hooks.FocusEditor()
	}
}

// beginModelPick replaces the error panel with a model list. The error state
// stays alive so Esc can return to it without resolving the dialog.
func (o *Overlays) beginModelPick() {
	if o.err == nil || len(o.models) < 2 {
		return
	}
	current := ""
	if o.hooks != nil {
		current = o.hooks.ModelName()
	}
	opts := make([]ask.Option, 0, len(o.models))
	for _, name := range o.models {
		label := name
		if name == current {
			label += " (current)"
		}
		opts = append(opts, ask.Option{Label: label})
	}
	o.modelPick = &ask.Dialog{
		Title:     "Select model",
		Hint:      chrome.AskHint("↑↓ move", "select", "back"),
		Options:   opts,
		ShowCount: true,
	}
}

func (o *Overlays) dismissError() {
	was := o.err != nil || o.modelPick != nil
	o.err = nil
	o.modelPick = nil
	if !was {
		return
	}
	if o.activity != nil && o.activity.Current == controller.ActivityAwaitingApproval {
		o.activity.Apply(controller.ActivityIdle)
	}
	if o.composer != nil {
		o.composer.FocusChat()
	}
}

// resolveError clears the overlay and delivers the reply to the shell hooks:
// nobody waits on this dialog, so unlike the ask overlays there is no reply chan.
func (o *Overlays) resolveError(r controller.ErrorReply) {
	if o.err == nil && o.modelPick == nil {
		return
	}
	text := ""
	if o.err != nil {
		text = o.err.Message
	}
	o.dismissError()
	if o.hooks != nil {
		o.hooks.ResolveErrorReply(r, text)
	}
}

// ResolveError sends an error-dialog reply and clears the overlay.
func (o *Overlays) ResolveError(r controller.ErrorReply) {
	o.resolveError(r)
}

// handleErrorKey forwards keys to the dialog; a committed row opens the model
// picker, resolves its reply, or dismisses when Esc was pressed.
func (o *Overlays) handleErrorKey(ctx *components.EventContext, e xui.KeyEvent) bool {
	st := o.err
	if st == nil || !e.Press {
		return false
	}
	if pick, chosen := st.HandleKey(e); chosen {
		choices := o.errorChoices()
		if pick < 0 || pick >= len(choices) {
			o.resolveError(controller.ErrorReply{})
		} else if choices[pick].switchModel {
			o.beginModelPick()
		} else {
			o.resolveError(choices[pick].reply)
		}
	}
	ctx.ConsumeAndRedraw()
	return true
}

// handleModelPickKey owns the picker: Esc goes back to the error dialog, and
// Enter resolves a switch-and-retry reply with the chosen model.
func (o *Overlays) handleModelPickKey(ctx *components.EventContext, e xui.KeyEvent) bool {
	st := o.modelPick
	if st == nil || !e.Press {
		return false
	}
	if pick, chosen := st.HandleKey(e); chosen {
		if pick < 0 {
			o.modelPick = nil
		} else if pick < len(o.models) {
			o.resolveError(controller.ErrorReply{Retry: true, Model: o.models[pick]})
		}
	}
	ctx.ConsumeAndRedraw()
	return true
}
