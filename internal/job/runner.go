package job

import (
	"context"
	"iter"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
)

// RunEnv is the in-memory execution context a [Runner] sees for one job.
//
// Log lines are persisted to events.jsonl so [Manager.Log] can stream them.
// Progress and the final summary are not callbacks: the Runner yields them
// as [Event] values from Run.
type RunEnv struct {
	Job   Meta
	Model core.ModelConfig // read-only spawn snapshot
	Log   func(message string)
}

// EventKind classifies an [Event] yielded by a [Runner].
type EventKind int8

const (
	// EventProgress is a structured tool update for the parent TUI.
	EventProgress EventKind = iota
	// EventDone is the terminal event: exactly one per run, carrying the
	// final summary (possibly empty). Its paired error, when non-nil, marks
	// the run failed; Summary may still hold partial text from a failed run.
	EventDone
)

// Progress is a structured live update from a running job (UI overlay, not LLM context).
type Progress struct {
	JobID           string
	ParentToolUseID string // parent agent tool_use id when known
	ToolUseID       string
	Name            string
	Status          string // session.ToolStatus.String(); decode with session.ParseToolStatus
	Detail          string
	JobStatus       Status // terminal job lifecycle update; empty for tool progress
	Result          string
	Error           string
	Time            time.Time
}

// Event is one update a [Runner] yields while a job runs.
type Event struct {
	Kind     EventKind
	Progress Progress // Kind == EventProgress
	Summary  string   // Kind == EventDone: final result text
}

// Runner executes job work. Implementations must respect ctx cancellation.
//
// Run streams [EventProgress] yields while the work runs and ends with one
// [EventDone] yield carrying the summary; a non-nil paired error marks the
// run failed. The manager maps ctx cancellation to [StatusCancelled]
// ([StatusTimedOut] on deadline) and writes the summary to result.md, so
// runners never touch the store or subscribers directly.
type Runner interface {
	Run(ctx context.Context, env RunEnv) iter.Seq2[Event, error]
}
