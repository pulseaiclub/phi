package ext

import "context"

// Context is passed to event handlers and command handlers.
type Context struct {
	Context   context.Context
	Cwd       string
	SessionID string
	HasUI     bool
	UI        UI
}

// ConfirmRequest describes a modal yes/no dialog.
type ConfirmRequest struct {
	Title   string
	Message string
	Yes     string // default "Yes"
	No      string // default "No"
	Danger  bool   // style Yes as destructive
}

// ConfirmReply is the user's choice.
type ConfirmReply struct {
	OK bool
}

// SelectRequest describes a single-choice list dialog.
type SelectRequest struct {
	Title   string
	Message string
	Options []string
	Default int // preselected index; out of range selects the first
}

// SelectReply is the user's choice. OK is false when the dialog was cancelled,
// had no options, or the host has no surface to show it on.
type SelectReply struct {
	Index int
	Value string
	OK    bool
}

// InputRequest describes a single-line text prompt.
type InputRequest struct {
	Title       string
	Message     string
	Placeholder string // hint shown while the field is empty
	Default     string // initial text
	Password    bool   // mask the text while typing
}

// InputReply is the entered text. OK is false when the prompt was cancelled or
// the host has no surface to show it on.
type InputReply struct {
	Value string
	OK    bool
}

// ProgressRequest updates one keyed progress indicator in the host footer.
// Total 0 means indeterminate; Done clears the key. Fire-and-forget.
type ProgressRequest struct {
	Key     string // stable per operation; empty = the caller's default slot
	Label   string
	Current int
	Total   int
	Done    bool
}

// UI is the interactive surface available to extensions.
// Headless/run mode may provide a no-op or deny-by-default implementation.
type UI interface {
	Notify(message, kind string) // kind: info | warning | error
	Confirm(title, message string) bool
	ConfirmOpts(ConfirmRequest) ConfirmReply
	SetStatus(key, text string) // empty text clears
	Select(SelectRequest) SelectReply
	Input(InputRequest) InputReply
	Progress(ProgressRequest)
}

// NopUI is the deny-by-default UI: toasts, status and progress updates are
// dropped and every dialog returns OK=false. It is the leaf of a host UI chain
// and the default for hosts with no interactive surface (phi run, tests,
// sub-agents), so a Context.UI is never nil.
type NopUI struct{}

func (NopUI) Notify(_, _ string)                      {}
func (NopUI) Confirm(_, _ string) bool                { return false }
func (NopUI) ConfirmOpts(ConfirmRequest) ConfirmReply { return ConfirmReply{} }
func (NopUI) SetStatus(_, _ string)                   {}
func (NopUI) Select(SelectRequest) SelectReply        { return SelectReply{} }
func (NopUI) Input(InputRequest) InputReply           { return InputReply{} }
func (NopUI) Progress(ProgressRequest)                {}

var _ UI = NopUI{}
