package commands

import (
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/session"
)

func (s *SessionCommands) registerSpec(r *CommandRegistry) {
	r.Register(Command{
		Name:        "spec",
		Description: "Draft a read-only spec for review before implementation",
		Slash:       true,
		NeedsArgs:   true,
		Run:         s.startSpec,
	})
}

func (s *SessionCommands) startSpec(ctx Context, args []string) {
	task := strings.Join(args, " ")
	if strings.TrimSpace(task) == "" {
		ctx.Toast("Usage: /spec <task>", toast.ToastWarning, 3*time.Second)
		return
	}
	if s.ui.StreamActive() {
		ctx.Toast(
			"Wait for the current task or finish the review before starting /spec.",
			toast.ToastWarning,
			3*time.Second,
		)
		return
	}
	if err := s.Ctrl.StartSpecDraft(task); err != nil {
		ctx.Toast("Cannot start spec draft: "+err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	s.resetSessionView()
	// Like a normal submit, show the task before the engine appends it to disk.
	s.Transcript.ApplySession(session.UserAppend{Text: task})
	s.Transcript.Sync()
	s.Transcript.StickToBottom()
	ctx.Toast("Drafting a spec — the workspace will remain read-only until review.", toast.ToastSuccess, 3*time.Second)
}
