// Package ui bridges extension UI effects (toasts, confirms, footer status) onto
// the host surface that should show them.
//
// It is a toolkit over ext.UI rather than one implementation, so a host composes
// the behavior it wants instead of branching on mode:
//
//	ui.Chain(ui.Funcs{...},           // the surface: TUI bus, a writer, …
//	    ui.Log(os.Stderr),             // outermost: sees everything extensions emit
//	    ui.MinLevel(ui.Warning),       // then drop chatty info toasts
//	    ui.AutoConfirm(ui.PolicyDeny), // and never prompt
//	)
//
// The primitives compose orthogonally: Funcs turns functions into a UI,
// Interceptor layers cross-cutting behavior around one, Multi fans effects out
// to several. ext.NopUI is the drop-everything leaf for hosts with no surface.
package ui

import ext "github.com/pulseaiclub/phi/ext/go"

// Funcs adapts functions to ext.UI. A nil function degrades instead of
// panicking — toasts and status updates are dropped, a confirm is refused — the
// same defaults as ext.NopUI, so a host wires only the effects it can show.
type Funcs struct {
	NotifyFn    func(message, kind string)
	ConfirmFn   func(req ext.ConfirmRequest) ext.ConfirmReply
	SetStatusFn func(key, text string)
	SelectFn    func(req ext.SelectRequest) ext.SelectReply
	InputFn     func(req ext.InputRequest) ext.InputReply
	ProgressFn  func(req ext.ProgressRequest)
}

// Notify shows a toast; kind is info | warning | error (see Kind).
func (u Funcs) Notify(message, kind string) {
	if u.NotifyFn != nil {
		u.NotifyFn(message, kind)
	}
}

// Confirm is ConfirmOpts with default labels.
func (u Funcs) Confirm(title, message string) bool {
	return u.ConfirmOpts(ext.ConfirmRequest{Title: title, Message: message}).OK
}

// ConfirmOpts shows a modal yes/no dialog and returns the user's choice.
func (u Funcs) ConfirmOpts(req ext.ConfirmRequest) ext.ConfirmReply {
	if u.ConfirmFn != nil {
		return u.ConfirmFn(req)
	}
	return ext.ConfirmReply{}
}

// SetStatus updates a footer status slot; empty text clears it.
func (u Funcs) SetStatus(key, text string) {
	if u.SetStatusFn != nil {
		u.SetStatusFn(key, text)
	}
}

// Select shows a list and returns the selected value, or OK=false when cancelled.
func (u Funcs) Select(req ext.SelectRequest) ext.SelectReply {
	if u.SelectFn != nil {
		return u.SelectFn(req)
	}
	return ext.SelectReply{}
}

// Input asks for one line of text, or returns OK=false when cancelled.
func (u Funcs) Input(req ext.InputRequest) ext.InputReply {
	if u.InputFn != nil {
		return u.InputFn(req)
	}
	return ext.InputReply{}
}

// Progress updates a keyed progress indicator; a nil callback drops the update.
func (u Funcs) Progress(req ext.ProgressRequest) {
	if u.ProgressFn != nil {
		u.ProgressFn(req)
	}
}

var _ ext.UI = Funcs{}
