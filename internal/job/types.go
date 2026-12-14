package job

import (
	"fmt"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
)

// Status is the lifecycle state of a job.
type Status string

// Job lifecycle status values.
const (
	// StatusStarting means the job was accepted and a goroutine is about to run.
	// There is no wait queue: when MaxConcurrent slots are full, Spawn returns
	// [ErrBusy] instead of enqueueing.
	StatusStarting  Status = "starting"
	StatusRunning   Status = "running"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
	StatusTimedOut  Status = "timed_out"
)

// Terminal reports whether no further work will run.
func (s Status) Terminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusCancelled, StatusTimedOut:
		return true
	default:
		return false
	}
}

// Meta is persisted as meta.json.
type Meta struct {
	ID string `json:"id"`
	// ParentID is the parent session or job id (opaque to this package).
	ParentID string `json:"parent_id,omitempty"`
	// Specialist is the manifest name the job runs as.
	Specialist string `json:"specialist,omitempty"`
	// Role is the legacy pre-specialist field; Store.Load migrates it.
	Role string `json:"role,omitempty"`
	// Instructions is the specialist prompt body resolved at spawn time, so
	// the runner never needs the manifest registry again.
	Instructions string           `json:"instructions,omitempty"`
	Tools        []string         `json:"tools,omitempty"` // tool categories / ids for the child
	Prompt       string           `json:"prompt"`
	Description  string           `json:"description,omitempty"`
	WorkDir      string           `json:"workdir,omitempty"`
	Status       Status           `json:"status"`
	CreatedAt    time.Time        `json:"created_at"`
	StartedAt    time.Time        `json:"started_at,omitempty"`
	FinishedAt   time.Time        `json:"finished_at,omitempty"`
	Error        string           `json:"error,omitempty"`
	ResultPath   string           `json:"result_path,omitempty"`
	EventsPath   string           `json:"events_path,omitempty"`
	Dir          string           `json:"dir"`
	Model        core.ModelConfig `json:"model,omitempty"`
}

// Info is a list/get snapshot.
type Info struct {
	Meta
}

// SpawnRequest configures a new job in memory. Specialist, Instructions,
// Tools, and Model are resolved by the caller (the agent tool) from the
// specialist manifest plus the session model; the manager treats them as
// opaque spawn-time snapshots.
type SpawnRequest struct {
	Prompt          string
	Description     string
	ParentID        string // parent session or parent job id (opaque to this package)
	ParentToolUseID string // parent agent tool_use id for TUI nesting (not persisted)
	Specialist      string
	Instructions    string
	Tools           []string
	Model           core.ModelConfig
	WorkDir         string
	Timeout         time.Duration // 0 = no run timeout; Cancel still works
}

func (r SpawnRequest) validate() error {
	if r.Prompt == "" {
		return fmt.Errorf("%w: prompt is required", ErrInvalid)
	}
	if r.Specialist == "" {
		return fmt.Errorf("%w: specialist is required", ErrInvalid)
	}
	if r.Model.Name == "" {
		return fmt.Errorf("%w: model is required for specialist %q", ErrInvalid, r.Specialist)
	}
	return nil
}

// Event is one JSONL log line.
type Event struct {
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
}

// WaitResult is returned by Wait / Task.
type WaitResult struct {
	Info    Info
	Summary string // contents of result.md when present
}

// RecoveryMode controls how [New] treats leftover non-terminal jobs on disk.
type RecoveryMode int

const (
	// RecoverMarkFailed marks starting/running jobs as failed (default).
	// Safe for TUI / CLI restarts so Wait/Cancel do not see zombies.
	RecoverMarkFailed RecoveryMode = iota
	// RecoverIgnore leaves disk state unchanged (tests / manual inspection).
	RecoverIgnore
)
