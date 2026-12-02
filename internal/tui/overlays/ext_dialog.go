package overlays

import (
	"github.com/pulseaiclub/xui"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/ask"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

func (o *Overlays) beginExtSelect(msg controller.OverlayMsg) {
	o.cancelExtDialogs()
	o.beginExtSelectState(msg)
}

func (o *Overlays) beginExtSelectState(msg controller.OverlayMsg) {
	options := make([]ask.Option, len(msg.Options))
	for i, option := range msg.Options {
		options[i] = ask.Option{Label: option}
	}
	dialog := &ask.Dialog{
		Title: msg.Title, Message: msg.Message,
		Hint: chrome.AskHint("↑↓ move", "select", "cancel"), Options: options,
	}
	if len(options) > 0 {
		index := max(0, min(msg.Default, len(options)-1))
		for range index {
			dialog.HandleKey(xui.KeyEvent{Press: true, Code: xui.KeyDown})
		}
	}
	o.selectUI = dialog
	o.selectReply = msg.SelectReply
	o.prepareExtDialog()
}

func (o *Overlays) beginExtInput(msg controller.OverlayMsg) {
	o.cancelExtDialogs()
	o.beginExtInputState(msg)
}

func (o *Overlays) beginExtInputState(msg controller.OverlayMsg) {
	input := &ask.Input{
		Title: msg.Title, Message: msg.Message,
		Placeholder: msg.Placeholder, Password: msg.Password,
	}
	input.SetDefault(msg.Value)
	o.inputUI = input
	o.inputReply = msg.InputReply
	o.prepareExtDialog()
}

func (o *Overlays) prepareExtDialog() {
	if o.err != nil {
		o.resolveError(controller.ErrorReply{})
	}
	if o.composer != nil {
		o.composer.HideCompleters()
		o.composer.HidePalette()
	}
	if o.activity != nil {
		o.activity.Apply(controller.ActivityAwaitingApproval)
	}
	if o.hooks != nil {
		o.hooks.FocusEditor()
	}
}

func (o *Overlays) cancelExtDialogs() {
	o.resolveExtConfirm(controller.ExtConfirmReply{})
	o.resolveExtSelect(ext.SelectReply{})
	o.resolveExtInput(ext.InputReply{})
}

func (o *Overlays) resolveExtSelect(reply ext.SelectReply) {
	ch := o.selectReply
	o.selectUI, o.selectReply = nil, nil
	if o.activity != nil && o.activity.Current == controller.ActivityAwaitingApproval && o.confirm == nil {
		o.activity.Apply(controller.ActivityIdle)
	}
	if o.composer != nil {
		o.composer.FocusChat()
	}
	if ch != nil {
		select {
		case ch <- reply:
		default:
		}
	}
}

func (o *Overlays) resolveExtInput(reply ext.InputReply) {
	ch := o.inputReply
	o.inputUI, o.inputReply = nil, nil
	if o.activity != nil && o.activity.Current == controller.ActivityAwaitingApproval && o.confirm == nil &&
		o.selectUI == nil {
		o.activity.Apply(controller.ActivityIdle)
	}
	if o.composer != nil {
		o.composer.FocusChat()
	}
	if ch != nil {
		select {
		case ch <- reply:
		default:
		}
	}
}

func (o *Overlays) dismissExtDialog() { o.cancelExtDialogs() }

func (o *Overlays) handleExtDialogKey(ctx *components.EventContext, e xui.KeyEvent) bool {
	if o.selectUI != nil {
		pick, chosen := o.selectUI.HandleKey(e)
		if chosen {
			reply := ext.SelectReply{}
			if pick >= 0 && pick < len(o.selectUI.Options) {
				reply = ext.SelectReply{Index: pick, Value: o.selectUI.Options[pick].Label, OK: true}
			}
			o.resolveExtSelect(reply)
		}
		ctx.ConsumeAndRedraw()
		return true
	}
	if o.inputUI != nil {
		done, accept := o.inputUI.HandleKey(e)
		if done {
			reply := ext.InputReply{}
			if accept {
				reply = ext.InputReply{Value: o.inputUI.Value(), OK: true}
			}
			o.resolveExtInput(reply)
		}
		ctx.ConsumeAndRedraw()
		return true
	}
	return false
}

var _ = ask.Input{}
