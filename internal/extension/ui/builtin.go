package ui

import (
	"fmt"
	"io"

	ext "github.com/pulseaiclub/phi/ext/go"
)

// MinLevel drops toasts less severe than min. Severity says nothing about
// status updates or confirms, so those pass through untouched.
func MinLevel(min Kind) Interceptor {
	return Interceptor{Notify: func(message, kind string, next func(string, string)) {
		if ParseKind(kind) >= min {
			next(message, kind)
		}
	}}
}

// ConfirmPolicy is what a host does with a confirm it cannot or will not put to
// a user.
type ConfirmPolicy uint8

const (
	// PolicyAsk hands the confirm to the next layer — the user, when there is one.
	PolicyAsk ConfirmPolicy = iota
	// PolicyDeny refuses every confirm without asking; nothing downstream sees it.
	PolicyDeny
	// PolicyAllow approves every confirm without asking. Reserve it for sandboxes
	// and CI where the loaded extension set is trusted.
	PolicyAllow
)

// AutoConfirm answers every confirm per policy, leaving toasts and status alone.
// PolicyAsk is the identity: the chain continues to the next layer.
func AutoConfirm(policy ConfirmPolicy) Interceptor {
	var ok bool
	switch policy {
	case PolicyDeny:
	case PolicyAllow:
		ok = true
	default:
		return Interceptor{}
	}
	return Interceptor{Confirm: func(ext.ConfirmRequest, func(ext.ConfirmRequest) ext.ConfirmReply) ext.ConfirmReply {
		return ext.ConfirmReply{OK: ok}
	}}
}

// Log writes each toast to w as one line, "ext <level>: <message>", and passes
// it on. Status updates and confirms are not line-oriented and pass through
// untouched.
func Log(w io.Writer) Interceptor {
	return Interceptor{Notify: func(message, kind string, next func(string, string)) {
		fmt.Fprintf(w, "ext %s: %s\n", ParseKind(kind), message)
		next(message, kind)
	}}
}
