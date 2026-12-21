package commands

import (
	"time"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/transcript"
)

// sessionComposer is the composer surface session commands drive.
type sessionComposer interface {
	SetModelLabel(name, thinkLevel string)
	ShowSessionList(items []session.SessionMeta, currentID string, onAccept, onDelete func(id string))
	RefreshSessionList(items []session.SessionMeta)
}

// SessionCommands owns session command UI side effects.
type SessionCommands struct {
	Ctrl       *controller.EngineController
	Transcript *transcript.TranscriptPane
	Bus        *controller.Bus
	// Ext re-registers extension commands after a resume or fork rebinds the
	// engine to another session file.
	Ext *ExtCommands
	// Loops tears down /loop state on a session switch: loops belong to the
	// session that created them.
	Loops    *LoopCommands
	composer sessionComposer
	ui       HostUI
}

// NewSessionCommands builds session command handlers.
func NewSessionCommands(
	ctrl *controller.EngineController,
	tr *transcript.TranscriptPane,
	bus *controller.Bus,
	ext *ExtCommands,
	loops *LoopCommands,
	composer sessionComposer,
	ui HostUI,
) *SessionCommands {
	return &SessionCommands{
		Ctrl:       ctrl,
		Transcript: tr,
		Bus:        bus,
		Ext:        ext,
		Loops:      loops,
		composer:   composer,
		ui:         ui,
	}
}

// Register wires /sessions, /new, /fork and /compact into r.
func (s *SessionCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "new",
		Description: "Start a fresh empty session",
		Slash:       true,
		Insert:      "/new",
		Run: func(_ Context, _ []string) {
			s.NewSession()
		},
	})
	r.Register(Command{
		Name:        "sessions",
		Description: "Browse and resume sessions for this directory",
		Slash:       true,
		Insert:      "/sessions",
		Run: func(_ Context, _ []string) {
			s.Show()
		},
	})
	r.Register(Command{
		Name:        "fork",
		Description: "Copy this session at its current point into a new one",
		Slash:       true,
		Insert:      "/fork",
		Run: func(_ Context, args []string) {
			s.Fork(args)
		},
	})
	r.Register(Command{
		Name:        "compact",
		Description: "Compact this session's context now instead of waiting for the threshold",
		Slash:       true,
		Insert:      "/compact",
		Run: func(_ Context, args []string) {
			s.Compact(args)
		},
	})
}

// Show opens the session picker for the current session directory.
func (s *SessionCommands) Show() {
	dir, currentID := s.dirAndID()
	list, err := session.ListSessions(dir)
	if err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 3*time.Second)
		return
	}
	if len(list) == 0 {
		publishToast(s.Bus, "No sessions for this directory", toast.ToastWarning, 3*time.Second)
		return
	}
	if s.composer == nil {
		return // no composer surface in this wiring (partial test stubs)
	}
	s.composer.ShowSessionList(list, currentID, s.Accept, s.Delete)
}

func (s *SessionCommands) dirAndID() (dir, currentID string) {
	if s.Ctrl == nil {
		return "", ""
	}
	return s.Ctrl.SessionDir(), s.Ctrl.SessionID()
}

// Accept resumes the chosen session (used by the session list overlay).
func (s *SessionCommands) Accept(id string) {
	if s.blocked("resume") {
		return
	}
	s.resume(id)
}

// resume loads a prior session by id into the UI.
func (s *SessionCommands) resume(id string) {
	warn, err := s.Ctrl.Resume(id)
	if err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	if s.Ext != nil {
		s.Ext.Sync()
	}
	if s.Loops != nil {
		s.Loops.StopForSessionSwitch()
	}
	snap := s.Ctrl.ReplaySnapshot()
	s.Transcript.LoadReplay(snap)
	s.Transcript.Sync()
	s.Transcript.StickToBottom()
	s.refreshModel()
	msg := "Resumed " + session.ShortID(s.Ctrl.SessionID())
	if warn != "" {
		publishToast(s.Bus, msg+" · "+warn, toast.ToastWarning, 4*time.Second)
		return
	}
	publishToast(s.Bus, msg, toast.ToastSuccess, 3*time.Second)
}

// Delete removes a session chosen in the picker overlay (Ctrl+X, then Y).
// Deleting the current session also resets to a fresh one: the engine must
// not keep appending to a file the user asked to remove.
func (s *SessionCommands) Delete(id string) {
	if s.blocked("delete") {
		return
	}
	dir, currentID := s.dirAndID()
	resolved, err := session.DeleteSession(dir, id)
	if err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	publishToast(s.Bus, "Deleted "+session.ShortID(resolved), toast.ToastSuccess, 3*time.Second)
	if resolved == currentID {
		s.NewSession()
	}
	s.refreshPicker()
}

// refreshPicker re-lists sessions and pushes the rows into the open overlay
// in place, keeping the filter query instead of reopening via Show.
func (s *SessionCommands) refreshPicker() {
	if s.composer == nil {
		return
	}
	dir, _ := s.dirAndID()
	list, err := session.ListSessions(dir)
	if err != nil {
		return // listing worked moments ago; keep the rows already on screen
	}
	s.composer.RefreshSessionList(list)
}

// NewSession starts a new empty session. Blocks while a stream or extension command is active.
func (s *SessionCommands) NewSession() {
	if s.blocked("start a new session") {
		return
	}
	if err := s.Ctrl.NewSession(); err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	s.resetSessionView()
	publishToast(s.Bus, "New session "+session.ShortID(s.Ctrl.SessionID()), toast.ToastSuccess, 3*time.Second)
}

// Fork copies the current session at its current point: both sessions keep
// going from here with the same history. Anything typed after /fork is
// reported instead of ignored.
func (s *SessionCommands) Fork(args []string) {
	if len(args) > 0 {
		publishToast(s.Bus, "Usage: /fork", toast.ToastWarning, 3*time.Second)
		return
	}
	if s.blocked("fork") {
		return
	}
	id, err := s.Ctrl.ForkSession()
	if err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	if s.Ext != nil {
		s.Ext.Sync()
	}
	s.resetSessionView()
	publishToast(s.Bus, "Forked "+session.ShortID(id), toast.ToastSuccess, 3*time.Second)
}

// Compact compacts the session on demand. Automatic compaction waits for the
// context-window threshold, so this is the user's only way to reclaim context
// early — and the retry path when an automatic run failed.
func (s *SessionCommands) Compact(args []string) {
	if len(args) > 0 {
		publishToast(s.Bus, "Usage: /compact", toast.ToastWarning, 3*time.Second)
		return
	}
	if s.blocked("compact") {
		return
	}
	if s.Ctrl == nil {
		return // test stub without an engine
	}
	if err := s.Ctrl.Compact(); err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 4*time.Second)
	}
}

// blocked reports whether a session switch has to wait, and says why.
func (s *SessionCommands) blocked(action string) bool {
	if s.ui == nil || !s.ui.StreamActive() {
		return false
	}
	publishToast(
		s.Bus,
		"Cannot "+action+" while a reply or command is running",
		toast.ToastWarning,
		3*time.Second,
	)
	return true
}

// resetSessionView clears transient UI state when starting a new or forked session.
func (s *SessionCommands) resetSessionView() {
	if s.Loops != nil {
		s.Loops.StopForSessionSwitch() // loops belong to the outgoing session
	}
	s.Transcript.LoadReplay(s.Ctrl.ReplaySnapshot())
	s.Transcript.ResetSubagents()
	s.refreshModel()
	if s.ui != nil {
		s.ui.ResetActivity()
	}
	s.Transcript.Sync()
	s.Transcript.StickToBottom()
}

func (s *SessionCommands) refreshModel() {
	if s.composer != nil {
		s.composer.SetModelLabel(s.Ctrl.ModelName(), string(s.Ctrl.ThinkLevel()))
	}
}
