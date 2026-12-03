package controller

import "github.com/pulseaiclub/phi/internal/core"

// ExtConfirmReply is the user's response for an extension Confirm dialog.
type ExtConfirmReply struct {
	OK bool
}

// ErrorReply is the user's response to a loop-error dialog.
type ErrorReply struct {
	Retry bool   // re-run the last prompt
	Copy  bool   // copy the error text to the clipboard
	Model string // when set with Retry, switch to this model first
}

// LastPrompt is the most recent prompt submission, retained so an error
// dialog can offer Retry.
type LastPrompt struct {
	Text   string
	Skills []string
	Images []core.Image
}
