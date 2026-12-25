package controller

import (
	"time"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

// Msg is a UI-thread message. Producers send; Editor.Update applies.
// Share memory by communicating — not the other way around.
type Msg interface {
	isMsg()
}

// SubmitMsg asks the UI to accept a user prompt.
type SubmitMsg struct{ Text string }

func (SubmitMsg) isMsg() {}

// CancelStreamMsg aborts the in-flight agent stream.
type CancelStreamMsg struct{}

func (CancelStreamMsg) isMsg() {}

// SessionEventMsg carries a session model event from the agent pipeline.
type SessionEventMsg struct {
	Event session.Event
	Gen   int // zero for events not owned by a request
}

func (SessionEventMsg) isMsg() {}

// LoopStartedMsg marks a background submission as pending on the UI thread.
type LoopStartedMsg struct{ Gen int }

func (LoopStartedMsg) isMsg() {}

// LoopFinishedMsg ends the current stream before optionally showing an error.
type LoopFinishedMsg struct {
	Gen       int
	ErrorText string
	Cancelled bool
	// FinalText is the last assistant message's flat text, for consumers that
	// read the reply (a self-paced /loop reads its LOOP: control line from it).
	FinalText string
}

func (LoopFinishedMsg) isMsg() {}

// LoopTickMsg wakes the /loop scheduler on the UI goroutine. Published from a
// time.AfterFunc goroutine by the loop host; Seq invalidates ticks armed
// before the loop set changed.
type LoopTickMsg struct{ Seq int }

func (LoopTickMsg) isMsg() {}

// CompactionFinishedMsg reports a manual compaction result for UI presentation.
type CompactionFinishedMsg struct {
	Compacted    bool
	Err          error
	Cancelled    bool
	TokensBefore int
}

func (CompactionFinishedMsg) isMsg() {}

// FooterKind discriminates variants of FooterMsg.
type FooterKind int

const (
	FooterSetActivity FooterKind = iota
	FooterClearIfActivity
	FooterUpdateAvailable
)

// FooterMsg drives footer activity status and update hints.
type FooterMsg struct {
	Kind FooterKind

	Activity Activity // FooterSetActivity
	If       Activity // FooterClearIfActivity — Idle only when current still matches

	Latest  string // FooterUpdateAvailable
	Current string
}

func (FooterMsg) isMsg() {}

// ExtTopologyChangedMsg reports that the loaded extensions or what they
// register changed outside the palette — a manual reload, or an extension
// reloading itself. The Editor re-derives the slash surface from it.
type ExtTopologyChangedMsg struct{}

func (ExtTopologyChangedMsg) isMsg() {}

// ExtPromptMsg carries literal prompt text, not a composer slash command.
type ExtPromptMsg struct {
	runner    *core.Runner
	sessionID string
	text      string
}

func (ExtPromptMsg) isMsg() {}

// ToastMsg asks the Editor to show a transient overlay notification.
// Producers Publish this instead of holding a toast callback.
type ToastMsg struct {
	Message  string
	Kind     toast.ToastKind
	Duration time.Duration
}

func (ToastMsg) isMsg() {}

// ThemeMsg asks the Editor to switch the UI chrome theme by name.
type ThemeMsg struct{ Name string }

func (ThemeMsg) isMsg() {}

// MentionResultsMsg delivers async @-file search results to the UI goroutine.
type MentionResultsMsg struct {
	Gen   int
	Query string
	Paths []string
	// Truncated reports that more matches exist than Paths holds, so the
	// picker can say the list is partial instead of looking complete.
	Truncated bool
	ErrText   string
}

func (MentionResultsMsg) isMsg() {}

// BashSuggestion is one full-line completion for text typed in "!" mode. Score
// is the engine's ranking weight; IsPrefix distinguishes literal completions
// from fuzzy matches. Description explains the command or argument when known.
type BashSuggestion struct {
	Command     string
	Description string
	Score       float64
	IsPrefix    bool
}

// BashSuggestionsMsg delivers async "!" completions to the UI goroutine. Gen
// and Query let the composer drop a result the composer text has moved past.
type BashSuggestionsMsg struct {
	Gen     int
	Query   string
	Items   []BashSuggestion
	ErrText string
}

func (BashSuggestionsMsg) isMsg() {}

// OverlayKind discriminates ask/dismiss variants of OverlayMsg.
type OverlayKind int

const (
	OverlayExtConfirm OverlayKind = iota
	OverlayExtConfirmDismiss
	OverlayExtSelect
	OverlayExtInput
	OverlayExtDialogDismiss
	OverlayErrorAsk
	OverlayErrorDismiss
)

// OverlayMsg drives extension-confirm / loop-error UI.
// Kind selects which fields are meaningful; reply chans must be buffered(1).
type OverlayMsg struct {
	Kind OverlayKind

	// Extension confirm
	Title        string
	Message      string
	Yes          string
	No           string
	Danger       bool
	ConfirmReply chan ExtConfirmReply

	// Extension select
	Options     []string
	Default     int
	SelectReply chan ext.SelectReply

	// Extension input
	Placeholder string
	Value       string
	Password    bool
	InputReply  chan ext.InputReply

	// Loop-error dialog
	ErrorText string
}

func (OverlayMsg) isMsg() {}

// ExtProgressMsg updates one keyed extension progress slot; Key with Done=true clears it.
type ExtProgressMsg struct{ Progress ext.ProgressRequest }

func (ExtProgressMsg) isMsg() {}

// ExtCommandResultMsg delivers the result of an extension slash command.
type ExtCommandResultMsg struct {
	Gen       uint64
	Submit    string
	Toast     string
	Status    string
	StatusSet bool
	Err       string
}

func (ExtCommandResultMsg) isMsg() {}

// ExtSessionEffectsMsg applies toast/status from session lifecycle extensions.
type ExtSessionEffectsMsg struct {
	Toast     string
	Status    string
	StatusSet bool
}

func (ExtSessionEffectsMsg) isMsg() {}

// JobProgressMsg carries a live sub-agent tool update for the nested tree UI.
type JobProgressMsg struct {
	Progress job.Progress
}

func (JobProgressMsg) isMsg() {}

// DiffLoadedMsg returns an asynchronous /diff load to the UI goroutine. Local
// diffs may start one Git process per untracked file, so loading runs outside
// the UI loop; the result must come through the bus before the pane is updated.
// Generation lets the pane discard a result from a request the user already
// closed or replaced.
type DiffLoadedMsg struct {
	Generation uint64                 // identifies the latest open request
	Request    diffreview.DiffRequest // request that produced the result
	Text       string                 // unified diff output
	ErrorText  string                 // formatted load error, if any
}

func (DiffLoadedMsg) isMsg() {}

// BranchLabelMsg refreshes the path label's git branch after an external
// checkout (e.g. from another terminal or editor).
type BranchLabelMsg struct {
	Text string
}

func (BranchLabelMsg) isMsg() {}

// ModelChangeMsg carries a model-related update. Kind distinguishes the target:
// "model" → model name change, "think_level" → thinking level change.
type ModelChangeMsg struct {
	Kind  string
	Value string
}

func (ModelChangeMsg) isMsg() {}
