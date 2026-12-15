package transcript_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/block"
	"github.com/pulseaiclub/phi/internal/components/status"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
	"github.com/pulseaiclub/phi/internal/tui/transcript"
)

func TestSubagentStoreProgressAndResult(t *testing.T) {
	s := transcript.NewSubagentStore()
	s.ApplyProgress(job.Progress{
		JobID:           "job1",
		ParentToolUseID: "parent1",
		ToolUseID:       "c1",
		Name:            "read",
		Status:          "in-progress",
		Detail:          "a.go",
	})
	s.ApplyProgress(job.Progress{
		JobID:           "job1",
		ParentToolUseID: "parent1",
		ToolUseID:       "c1",
		Name:            "read",
		Status:          "done",
		Detail:          "a.go",
	})
	s.ApplyProgress(job.Progress{
		JobID:           "job1",
		ParentToolUseID: "parent1",
		ToolUseID:       "c2",
		Name:            "bash",
		Status:          "done",
		Detail:          "test",
	})

	kids := s.Children("parent1")
	require.Len(t, kids, 2)
	require.Equal(t, status.ToolDone, kids[0].Status)
	require.Equal(t, "read", kids[0].Name)
	byJob := s.ChildrenByJob("job1")
	require.Len(t, byJob, 2)

	s.ApplyResult("parent1", agenttool.ParseAgentResult(`{
		"job_id":"job1","status":"completed","label":"explore: find auth","summary":"## Ok"
	}`))
	// Recording the label must preserve the child rows.
	require.Len(t, s.Children("parent1"), 2, "children should not be cleared")
	require.Equal(t, "explore: find auth", s.Label("job1"))
	require.Empty(t, s.Label("job_missing"))
}

// A child keyed by tool_use id and a child keyed by the name+detail fallback
// are separate rows even when their parts spell the same string. A tool_use id
// with a separator inside is not reachable from the model, but it pins key
// injectivity so a later refactor cannot merge the branches back.
func TestSubagentStoreChildKeyKeepsBranchesApart(t *testing.T) {
	s := transcript.NewSubagentStore()
	require.True(t, s.ApplyProgress(job.Progress{
		JobID: "job1", ParentToolUseID: "parent1", ToolUseID: "n\x00d", Name: "n", Detail: "d", Status: "in-progress",
	}), "tool_use child should add a row")
	require.True(t, s.ApplyProgress(job.Progress{
		JobID: "job1", ParentToolUseID: "parent1", Name: "n", Detail: "d", Status: "in-progress",
	}), "fallback child should add a second row")
	require.Len(t, s.Children("parent1"), 2)

	// Same slot + same status is a no-op; a status change updates in place.
	require.False(t, s.ApplyProgress(job.Progress{
		JobID: "job1", ParentToolUseID: "parent1", Name: "n", Detail: "d", Status: "in-progress",
	}), "unchanged fallback child should be a no-op")
	require.True(t, s.ApplyProgress(job.Progress{
		JobID: "job1", ParentToolUseID: "parent1", Name: "n", Detail: "d", Status: "done",
	}), "status change should update in place")
	kids := s.Children("parent1")
	require.Len(t, kids, 2)
	require.Equal(t, status.ToolDone, kids[1].Status)
}

func TestApplyProgressReportsChange(t *testing.T) {
	s := transcript.NewSubagentStore()
	p := job.Progress{
		JobID:           "job1",
		ParentToolUseID: "parent1",
		ToolUseID:       "c1",
		Name:            "read",
		Status:          "in-progress",
		Detail:          "a.go",
	}
	require.True(t, s.ApplyProgress(p), "first apply should change")
	require.False(t, s.ApplyProgress(p), "identical apply should not change")
	p.Status = "done"
	require.True(t, s.ApplyProgress(p), "status change should dirty")
}

// Views is the /agents board feed: first-seen order, display-ready role, and
// the children snapshotted per view.
func TestSubagentStoreViewsOrderRoleAndChildren(t *testing.T) {
	s := transcript.NewSubagentStore()
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s.ApplyProgress(job.Progress{
		JobID: "job1", ParentToolUseID: "p1", ToolUseID: "c1",
		Name: "read", Detail: "a.go", Status: "in-progress", Role: job.RoleWorker, Time: start,
	})
	s.ApplyProgress(job.Progress{
		JobID: "job2", ParentToolUseID: "p2",
		Name: "grep", Detail: "todo", Status: "in-progress",
	})
	s.ApplyProgress(job.Progress{
		JobID: "job2", JobStatus: job.StatusFailed, Error: "boom", Role: job.RoleReview,
	})
	// A job that never reports a role anywhere falls back to explore.
	s.ApplyProgress(job.Progress{
		JobID: "job3", ParentToolUseID: "p3", Name: "ls", Status: "in-progress",
	})

	views := s.Views()
	require.Len(t, views, 3, "views follow first-seen order")
	require.Equal(t, "job1", views[0].JobID)
	require.Equal(t, job.RoleWorker, views[0].Role)
	require.Equal(t, start, views[0].Started)
	require.Equal(t, []block.ChildTool{{Name: "read", Detail: "a.go", Status: status.ToolRunning}}, views[0].Children)

	// A later role-bearing event wins over the earlier empty one.
	require.Equal(t, job.RoleReview, views[1].Role)
	require.Equal(t, job.StatusFailed, views[1].Status)
	require.Equal(t, "boom", views[1].Error)
	require.Empty(t, views[1].Started, "a time-less event leaves Started zero")
	require.Equal(t, job.RoleExplore, views[2].Role, "empty role normalizes to explore")

	// The snapshot must not alias the store: mutating it changes nothing.
	views[0].Children[0].Detail = "mutated"
	require.Equal(t, "a.go", s.Views()[0].Children[0].Detail)
}

// ApplyResult carries the role from agent_spawn / agent_wait output JSON.
func TestSubagentStoreResultRecordsRole(t *testing.T) {
	s := transcript.NewSubagentStore()
	s.ApplyResult(
		"p1",
		agenttool.ParseAgentResult(`{"job_id":"job1","status":"running","role":"review","label":"review: diff"}`),
	)
	views := s.Views()
	require.Len(t, views, 1)
	require.Equal(t, job.RoleReview, views[0].Role)
	require.Equal(t, "review: diff", views[0].Label)
}
