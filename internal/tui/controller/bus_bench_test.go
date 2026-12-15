package controller

// Benchmarks for the Bus publish path: every progress / stream event from any
// goroutine lands here before the UI goroutine drains it.

import (
	"testing"
	"time"

	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
)

func benchJobProgress(jobID, toolUseID string) JobProgressMsg {
	return JobProgressMsg{Progress: job.Progress{
		JobID: jobID, ToolUseID: toolUseID, Name: "read", Status: "in-progress", Detail: "engine.go",
		Time: time.Now(),
	}}
}

// BenchmarkBusPublishCoalesce replays the steady-state progress storm: the
// same tool slot updated again and again, so every publish hits the coalesce
// scan and replaces the pending row instead of growing the queue.
func BenchmarkBusPublishCoalesce(b *testing.B) {
	bus := NewBus(nil)
	for range 64 {
		bus.Publish(benchJobProgress("job-1", "tool-1"))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bus.Publish(benchJobProgress("job-1", "tool-1"))
	}
}

// BenchmarkBusPublishFourJobs emulates four live sub-agents updating distinct
// tool slots: the coalesce scan walks the whole pending queue per publish.
func BenchmarkBusPublishFourJobs(b *testing.B) {
	bus := NewBus(nil)
	for i := range 4 {
		for range 64 {
			bus.Publish(benchJobProgress("job-"+string(rune('a'+i)), "tool-"+string(rune('a'+i))))
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		slot := i % 4
		bus.Publish(benchJobProgress("job-"+string(rune('a'+slot)), "tool-"+string(rune('a'+slot))))
	}
}

// BenchmarkBusPublishAppend is the cold path: every publish grows the queue
// (no coalesce hit), which is what a burst of distinct events costs.
func BenchmarkBusPublishAppend(b *testing.B) {
	for i := 0; i < b.N; i++ {
		bus := NewBus(nil)
		bus.Publish(
			SessionEventMsg{
				Gen:   1,
				Event: session.ToolData{Run: session.ToolRun{Name: "read", Status: session.ToolInProgress}},
			},
		)
	}
}

// BenchmarkShouldPublishDedup guards the per-event dedup check: unchanged
// rows must not allocate, or a progress storm turns into GC pressure.
func BenchmarkShouldPublishDedup(b *testing.B) {
	c := &EngineController{lastJobProgress: make(map[progressSlot]progressSig)}
	p := benchJobProgress("job-1", "tool-1").Progress
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		c.shouldPublishJobProgress(p)
	}
}
