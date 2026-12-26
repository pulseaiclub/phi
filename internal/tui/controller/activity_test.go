package controller

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pulseaiclub/phi/internal/session"
)

// doneToolsSnap is a snapshot whose single tool call has finished: the state
// the session sits in while the next request is on the wire.
func doneToolsSnap() session.Snapshot {
	snap := session.Apply(session.Snapshot{}, session.AssistantMessageUpdate{Message: session.Message{
		ID:      "a1",
		State:   session.StateComplete,
		Content: []session.ContentBlock{{Type: session.BlockToolUse, ID: "t1", Name: "bash"}},
	}})
	return session.Apply(
		snap,
		session.ToolData{Run: session.ToolRun{ToolUseID: "t1", Name: "bash", Status: session.ToolDone}},
	)
}

// Without a pending request, finished tools leave the status slot idle.
func TestSyncFromSnapIdleAfterToolsDone(t *testing.T) {
	h := NewActivityHandler()
	h.Apply(ActivityTools)
	h.SyncFromSnap(doneToolsSnap())
	assert.Equal(t, ActivityIdle, h.Current)
	assert.False(t, h.TurnPending())
}

// The request-start event must hold the waiting indicator over the tool→LLM
// gap instead of dropping to idle — and keep Esc wired to the in-flight turn.
func TestSyncFromSnapHoldsWaitingAcrossToolGap(t *testing.T) {
	h := NewActivityHandler()
	h.Apply(ActivityTools)
	snap := session.Apply(doneToolsSnap(), session.RequestStarted{})
	h.SyncFromSnap(snap)
	assert.Equal(t, ActivityWaiting, h.Current)
	assert.True(t, h.TurnPending(), "the pending request must stay cancellable")
}

// Running tools outrank the pending request: tools may still be executing
// while the next request idles behind them.
func TestSyncFromSnapToolsOutrankPendingRequest(t *testing.T) {
	h := NewActivityHandler()
	snap := session.Apply(doneToolsSnap(), session.ToolData{
		Run: session.ToolRun{ToolUseID: "t2", Name: "grep", Status: session.ToolInProgress},
	})
	snap = session.Apply(snap, session.RequestStarted{})
	h.SyncFromSnap(snap)
	assert.Equal(t, ActivityTools, h.Current)
}

// Once tokens flow, "Awaiting reply…" must upgrade to "Generating…" — both for
// round two of a turn (current Waiting) and after a plain submit.
func TestSyncFromSnapStreamingUpgradesWaiting(t *testing.T) {
	snap := session.Apply(session.Snapshot{}, session.AssistantMessageUpdate{Message: session.Message{
		ID:    "a1",
		State: session.StateStreaming,
	}})
	for _, from := range []Activity{ActivityWaiting, ActivityIdle} {
		h := NewActivityHandler()
		h.Apply(from)
		h.SyncFromSnap(snap)
		assert.Equal(t, ActivityStreaming, h.Current, "from %v", from)
	}
}
