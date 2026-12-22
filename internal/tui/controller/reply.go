package controller

import "github.com/pulseaiclub/phi/internal/core"

// ErrorReply is the user's response to a loop-error dialog.
type ErrorReply struct {
	Retry bool
	Copy  bool
	Model string
}

// LastPrompt is the most recent prompt submission, retained for Retry.
type LastPrompt struct {
	Text   string
	Skills []string
	Images []core.Image
}
