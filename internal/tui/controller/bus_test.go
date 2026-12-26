package controller_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

func TestBusOnWakeOnceUntilDrain(t *testing.T) {
	var wakes int
	b := controller.NewBus(func() { wakes++ })
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t1", Status: "in-progress"}})
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t1", Status: "done"}})
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t2", Status: "done"}})
	require.Equal(t, 1, wakes, "wakes before Drain")
	batch := b.Drain()
	require.Len(t, batch, 2)
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t3", Status: "done"}})
	require.Equal(t, 2, wakes, "wakes after re-arm")
}

func TestBusCoalesceNonAdjacentAssistant(t *testing.T) {
	var wakes int
	b := controller.NewBus(func() { wakes++ })
	b.Publish(controller.SessionEventMsg{Event: session.AssistantMessageUpdate{Message: session.Message{
		ID: "a1", Text: "one", State: session.StateStreaming,
	}}})
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t1", Status: "in-progress"}})
	b.Publish(controller.SessionEventMsg{Event: session.AssistantMessageUpdate{Message: session.Message{
		ID: "a1", Text: "two", State: session.StateStreaming,
	}}})
	require.Equal(t, 1, wakes)
	batch := b.Drain()
	require.Len(t, batch, 2, "assistant coalesced across progress")
	te := batch[0].(controller.SessionEventMsg)
	upd := te.Event.(session.AssistantMessageUpdate)
	require.Equal(t, "two", upd.Message.Text)
}

func TestBusCoalesceJobProgressAcrossSession(t *testing.T) {
	b := controller.NewBus(nil)
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t1", Status: "in-progress"}})
	b.Publish(controller.SessionEventMsg{Event: session.AssistantMessageUpdate{Message: session.Message{
		ID: "a1", Text: "x", State: session.StateStreaming,
	}}})
	b.Publish(controller.JobProgressMsg{Progress: job.Progress{JobID: "j", ToolUseID: "t1", Status: "done"}})
	batch := b.Drain()
	require.Len(t, batch, 2)
	jp := batch[0].(controller.JobProgressMsg)
	require.Equal(t, "done", jp.Progress.Status)
}

func TestBusDoesNotCoalesceAcrossLoopGenerations(t *testing.T) {
	bus := controller.NewBus(nil)
	old := controller.SessionEventMsg{
		Gen:   1,
		Event: session.AssistantMessageUpdate{Message: session.Message{Text: "old"}},
	}
	current := controller.SessionEventMsg{
		Gen:   2,
		Event: session.AssistantMessageUpdate{Message: session.Message{Text: "new"}},
	}
	bus.Publish(old)
	bus.Publish(controller.LoopFinishedMsg{Gen: 1})
	bus.Publish(controller.LoopStartedMsg{Gen: 2})
	bus.Publish(current)
	require.Equal(
		t,
		[]controller.Msg{old, controller.LoopFinishedMsg{Gen: 1}, controller.LoopStartedMsg{Gen: 2}, current},
		bus.Drain(),
	)
}

// One loop gen issues a fresh RequestStarted per provider request. If the
// second request's assistant update coalesced into the first one's slot, it
// would be applied before the second RequestStarted and the batch would end
// with RequestPending stuck true — "Awaiting reply…" after the reply landed.
func TestBusDoesNotCoalesceAcrossRequestBoundary(t *testing.T) {
	bus := controller.NewBus(nil)
	rs1 := controller.SessionEventMsg{Gen: 1, Event: session.RequestStarted{}}
	au1 := controller.SessionEventMsg{Gen: 1, Event: session.AssistantMessageUpdate{Message: session.Message{
		ID: "a1", Text: "one", State: session.StateStreaming,
	}}}
	rs2 := controller.SessionEventMsg{Gen: 1, Event: session.RequestStarted{}}
	au2 := controller.SessionEventMsg{Gen: 1, Event: session.AssistantMessageUpdate{Message: session.Message{
		ID: "a2", Text: "two", State: session.StateStreaming,
	}}}
	bus.Publish(rs1)
	bus.Publish(au1)
	bus.Publish(rs2)
	bus.Publish(au2)
	batch := bus.Drain()
	require.Equal(t, []controller.Msg{rs1, au1, rs2, au2}, batch)

	var snap session.Snapshot
	for _, m := range batch {
		snap = session.Apply(snap, m.(controller.SessionEventMsg).Event)
	}
	assert.False(t, snap.RequestPending, "a drained batch must not end with a pending request")
}

func TestRedrawRelay_BindAfterBus(t *testing.T) {
	relay := controller.NewRedrawRelay()
	bus := controller.NewBus(relay.Fire)
	var n int
	relay.Bind(func() { n++ })
	bus.Publish(controller.SubmitMsg{Text: "y"})
	assert.GreaterOrEqual(t, n, 1)

	// Drain so the next Publish can re-arm wake + Fire.
	_ = bus.Drain()
	bus.Publish(controller.SubmitMsg{Text: "z"})
	assert.GreaterOrEqual(t, n, 2)
}
