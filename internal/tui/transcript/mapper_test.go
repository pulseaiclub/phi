package transcript_test

import (
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/block"
	"github.com/pulseaiclub/phi/internal/components/status"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
	"github.com/pulseaiclub/phi/internal/tui/transcript"
)

func TestMapperAgentBlockSummaryAndChildren(t *testing.T) {
	store := transcript.NewSubagentStore()
	store.ApplyProgress(job.Progress{
		JobID:           "job_1",
		ParentToolUseID: "call_agent",
		ToolUseID:       "c1",
		Name:            "read",
		Status:          "done",
		Detail:          "x.go",
	})

	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	m.Children = store.Children
	m.ChildrenByJob = store.ChildrenByJob

	snap := session.Snapshot{
		Messages: []session.Message{{
			ID:    "m1",
			Role:  session.RoleAssistant,
			State: session.StateComplete,
			Content: []session.ContentBlock{{
				Type:     session.BlockToolUse,
				ID:       "call_agent",
				Name:     "agent_spawn",
				Input:    `{"prompt":"p"}`,
				Complete: true,
			}},
		}},
		Tools: map[string]session.ToolRun{
			"call_agent": {
				ToolUseID: "call_agent",
				Name:      "agent_spawn",
				Status:    session.ToolDone,
				Detail:    "completed",
				Output: `{
  "job_id": "job_1",
  "status": "running"
}`,
			},
		},
	}

	entries, ids, dirty := m.Sync(nil, nil, snap)
	require.Len(t, entries, 1)
	require.Len(t, ids, 1)
	require.Equal(t, []int{0}, dirty)
	ab, ok := entries[0].(*block.AgentBlock)
	require.True(t, ok, "expected *block.AgentBlock, got %T", entries[0])
	assert.Empty(t, ab.Summary, "spawn output has no summary to render")
	require.Len(t, ab.Children, 1)
	require.Equal(t, "read", ab.Children[0].Name)
	require.Equal(t, status.ToolDone, ab.Status)
	assert.True(t, ab.HideName, "spawn title must not repeat the tool name")
	surf := ab.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 40}})
	txt := components.SurfaceText(surf)
	assert.NotContains(t, txt, `"job_id"`, "raw json leaked")
	assert.NotContains(t, txt, "agent_spawn", "tool name is noise next to the label")
}

// A completed job must stay silent on its spawn row: the summary is
// agent_wait's payload and showing both would duplicate it.
func TestMapperAgentSpawnRowHidesCompletedSummary(t *testing.T) {
	store := transcript.NewSubagentStore()
	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	m.ResultByJob = store.Result
	snap := session.Snapshot{
		Messages: []session.Message{{
			ID: "m1", Role: session.RoleAssistant, State: session.StateComplete,
			Content: []session.ContentBlock{{
				Type: session.BlockToolUse, ID: "call_agent", Name: "agent_spawn",
				Input: `{"prompt":"p"}`, Complete: true,
			}},
		}},
		Tools: map[string]session.ToolRun{
			"call_agent": {
				ToolUseID: "call_agent", Name: "agent_spawn", Status: session.ToolDone,
				Output: `{"job_id":"job_ok","status":"running"}`,
			},
		},
	}

	entries, ids, _ := m.Sync(nil, nil, snap)
	store.ApplyProgress(job.Progress{
		JobID: "job_ok", ParentToolUseID: "call_agent",
		JobStatus: job.StatusCompleted, Result: "## Findings\n\n- ok",
	})
	entries, _, dirty := m.Sync(entries, ids, snap)
	require.Empty(t, dirty, "a completed summary changes nothing on the spawn row")
	ab, ok := entries[0].(*block.AgentBlock)
	require.True(t, ok)
	assert.Equal(t, status.ToolDone, ab.Status)
	assert.Empty(t, ab.Summary, "completed summary belongs to agent_wait")
	assert.Empty(t, ab.Error)
}

func TestMapperAgentFailureUsesTerminalProgress(t *testing.T) {
	store := transcript.NewSubagentStore()
	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	m.ResultByJob = store.Result
	snap := session.Snapshot{
		Messages: []session.Message{{
			ID: "m1", Role: session.RoleAssistant, State: session.StateComplete,
			Content: []session.ContentBlock{{
				Type: session.BlockToolUse, ID: "call_agent", Name: "agent_spawn",
				Input: `{"prompt":"p"}`, Complete: true,
			}},
		}},
		Tools: map[string]session.ToolRun{
			"call_agent": {
				ToolUseID: "call_agent", Name: "agent_spawn", Status: session.ToolDone,
				Output: `{"job_id":"job_failed","status":"running"}`,
			},
		},
	}

	entries, ids, _ := m.Sync(nil, nil, snap)
	store.ApplyProgress(job.Progress{
		JobID: "job_failed", ParentToolUseID: "call_agent", JobStatus: job.StatusFailed,
		Error: "LLM API error (401): invalid API key",
	})
	entries, _, dirty := m.Sync(entries, ids, snap)
	require.Equal(t, []int{0}, dirty)
	agentBlock, ok := entries[0].(*block.AgentBlock)
	require.True(t, ok)
	assert.Equal(t, status.ToolError, agentBlock.Status)
	assert.Equal(t, "LLM API error (401): invalid API key", agentBlock.Error)
	assert.True(t, agentBlock.Expanded)
	rendered := components.SurfaceText(agentBlock.Draw(components.DrawContext{
		Max: components.Size{Width: 100, Height: 20},
	}))
	assert.Contains(t, rendered, "LLM API error (401)")
}

func TestMapperAgentWaitSummaryOnly(t *testing.T) {
	store := transcript.NewSubagentStore()
	store.ApplyProgress(job.Progress{
		JobID:           "job_w",
		ParentToolUseID: "call_spawn",
		ToolUseID:       "c1",
		Name:            "grep",
		Status:          "done",
		Detail:          "Tree",
	})

	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	m.Children = store.Children
	m.ChildrenByJob = store.ChildrenByJob

	// In-progress wait: title only, no duplicated child tree.
	snap := session.Snapshot{
		Messages: []session.Message{{
			ID:    "m1",
			Role:  session.RoleAssistant,
			State: session.StateComplete,
			Content: []session.ContentBlock{{
				Type:     session.BlockToolUse,
				ID:       "call_wait",
				Name:     "agent_wait",
				Input:    `{"job_id":"job_w"}`,
				Complete: true,
			}},
		}},
		Tools: map[string]session.ToolRun{
			"call_wait": {
				ToolUseID: "call_wait",
				Name:      "agent_wait",
				Status:    session.ToolInProgress,
				Detail:    "job_w",
			},
		},
	}

	entries, _, _ := m.Sync(nil, nil, snap)
	ab, ok := entries[0].(*block.AgentBlock)
	require.True(t, ok, "expected *block.AgentBlock, got %T", entries[0])
	require.Empty(t, ab.Children, "wait must not show spawn children")

	// Done wait: markdown summary only.
	snap.Tools["call_wait"] = session.ToolRun{
		ToolUseID: "call_wait",
		Name:      "agent_wait",
		Status:    session.ToolDone,
		Detail:    "completed",
		Output: `{
  "job_id": "job_w",
  "status": "completed",
  "summary": "## Done\n\n- ok"
}`,
	}
	entries, _, dirty := m.Sync(entries, []string{"call_wait"}, snap)
	require.Equal(t, []int{0}, dirty, "dirty after summary change")
	ab, ok = entries[0].(*block.AgentBlock)
	require.True(t, ok, "expected *block.AgentBlock, got %T", entries[0])
	require.Empty(t, ab.Children, "wait children still set")
	assert.Contains(t, ab.Summary, "Done")
	require.True(t, ab.Expanded, "expected expand when summary present")
}

// A wait row carries only a job id in its args: the title has to show the job's
// label, not the id, while the wait is still blocking.
func TestMapperAgentWaitRowShowsJobLabel(t *testing.T) {
	store := transcript.NewSubagentStore()
	store.ApplyResult("call_spawn", agenttool.ParseAgentResult(`{
		"job_id":"job_w","status":"running","label":"explore: find auth"
	}`))

	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	m.Children = store.Children
	m.ChildrenByJob = store.ChildrenByJob
	m.LabelByJob = store.Label

	snap := session.Snapshot{
		Messages: []session.Message{{
			ID:    "m1",
			Role:  session.RoleAssistant,
			State: session.StateComplete,
			Content: []session.ContentBlock{{
				Type:     session.BlockToolUse,
				ID:       "call_wait",
				Name:     "agent_wait",
				Input:    `{"job_id":"job_w"}`,
				Complete: true,
			}},
		}},
		Tools: map[string]session.ToolRun{
			"call_wait": {
				ToolUseID: "call_wait",
				Name:      "agent_wait",
				Status:    session.ToolInProgress,
				Detail:    "job_w",
			},
		},
	}

	entries, _, _ := m.Sync(nil, nil, snap)
	ab, ok := entries[0].(*block.AgentBlock)
	require.True(t, ok, "expected *block.AgentBlock, got %T", entries[0])
	assert.Equal(t, "explore: find auth", ab.Detail)
	assert.False(t, ab.HideName, "wait rows keep the tool name to stay distinct")

	// Unknown job: the raw detail survives instead of rendering an empty title.
	snap.Tools["call_wait"] = session.ToolRun{
		ToolUseID: "call_wait",
		Name:      "agent_wait",
		Status:    session.ToolInProgress,
		Detail:    "job_unknown",
	}
	entries, _, _ = m.Sync(entries, []string{"call_wait"}, snap)
	ab, ok = entries[0].(*block.AgentBlock)
	require.True(t, ok, "expected *block.AgentBlock, got %T", entries[0])
	assert.Equal(t, "job_unknown", ab.Detail)
}

func TestMapperSyncDirtyOnlyChangedRows(t *testing.T) {
	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	snap := session.Snapshot{
		Messages: []session.Message{
			{
				ID:    "u1",
				Role:  session.RoleUser,
				State: session.StateComplete,
				Text:  "hello",
			},
			{
				ID:    "a1",
				Role:  session.RoleAssistant,
				State: session.StateStreaming,
				Content: []session.ContentBlock{
					{Type: session.BlockText, Text: "hi"},
				},
			},
		},
	}
	entries, ids, dirty := m.Sync(nil, nil, snap)
	require.Len(t, dirty, 2, "initial dirty")

	// Stream more assistant text — only assistant row should be dirty.
	snap.Messages[1].Content[0].Text = "hi there"
	entries, ids, dirty = m.Sync(entries, ids, snap)
	require.Equal(t, []int{1}, dirty, "stream dirty")
	ab, ok := entries[1].(*block.AssistantBlock)
	require.True(t, ok)
	require.Equal(t, "hi there", ab.Text)

	// No-op sync — nothing dirty.
	entries, ids, dirty = m.Sync(entries, ids, snap)
	require.Empty(t, dirty, "noop dirty")

	// Append a new user message — only the new index dirty.
	snap.Messages = append(snap.Messages, session.Message{
		ID:    "u2",
		Role:  session.RoleUser,
		State: session.StateComplete,
		Text:  "more",
	})
	_, _, dirty = m.Sync(entries, ids, snap)
	require.Equal(t, []int{2}, dirty, "append dirty")
}

func TestMapperToolExpandedFromRun(t *testing.T) {
	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	snap := session.Snapshot{
		Messages: []session.Message{{
			ID: "a1", Role: session.RoleAssistant, State: session.StateComplete,
			Content: []session.ContentBlock{{Type: session.BlockToolUse, ID: "t1", Name: "plan"}},
		}},
		Tools: map[string]session.ToolRun{
			"t1": {
				ToolUseID: "t1", Name: "plan", Status: session.ToolDone,
				Detail: "plan", Output: "# steps\n1. a", Expanded: true,
			},
		},
	}
	entries, _, _ := m.Sync(nil, nil, snap)
	require.Len(t, entries, 1)
	tb, ok := entries[0].(*block.ToolBlock)
	require.True(t, ok)
	assert.True(t, tb.Expanded)
	assert.Equal(t, "# steps\n1. a", tb.Output)
}

// An edit row is a plain tool row like any other: the raw patch stays in the
// output (a diff is for /diff to view), and a run that changes in place
// (streaming, then done) patches the same block.
func TestMapperEditToolRendersPlainRow(t *testing.T) {
	m := transcript.NewMapper(components.DefaultTheme(), nil, nil)
	patch := "x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n"
	snap := session.Snapshot{
		Messages: []session.Message{{
			ID: "a1", Role: session.RoleAssistant, State: session.StateComplete,
			Content: []session.ContentBlock{{Type: session.BlockToolUse, ID: "t1", Name: "edit"}},
		}},
		Tools: map[string]session.ToolRun{
			"t1": {
				ToolUseID: "t1", Name: "edit", Status: session.ToolInProgress,
				Detail: "x.go", Output: patch,
			},
		},
	}
	entries, ids, _ := m.Sync(nil, nil, snap)
	require.Len(t, entries, 1)
	tb, ok := entries[0].(*block.ToolBlock)
	require.True(t, ok, "expected *block.ToolBlock, got %T", entries[0])
	assert.Equal(t, patch, tb.Output)
	assert.True(t, tb.Expanded, "an in-progress row with output stays open")

	// A finished run still patches the same block in place.
	snap.Tools["t1"] = session.ToolRun{
		ToolUseID: "t1", Name: "edit", Status: session.ToolDone, Detail: "x.go", Output: patch,
	}
	entries, _, dirty := m.Sync(entries, ids, snap)
	require.Len(t, entries, 1)
	tb, ok = entries[0].(*block.ToolBlock)
	require.True(t, ok)
	assert.Equal(t, status.ToolDone, tb.Status)
	assert.Equal(t, []int{0}, dirty, "the status changed the row")

	// A completed edit on a reloaded session starts collapsed — no diff block
	// opens itself anymore.
	entries, ids, _ = transcript.NewMapper(components.DefaultTheme(), nil, nil).Sync(nil, nil, snap)
	require.Len(t, entries, 1)
	tb, ok = entries[0].(*block.ToolBlock)
	require.True(t, ok)
	assert.False(t, tb.Expanded, "a done edit row starts collapsed")

	// The user's expansion outlives later patches of the same run.
	tb.Handle(&components.EventContext{}, xui.KeyEvent{Code: xui.KeyEnter, Press: true})
	snap.Tools["t1"] = session.ToolRun{
		ToolUseID: "t1", Name: "edit", Status: session.ToolDone, Detail: "x.go, y.go", Output: patch,
	}
	entries, _, _ = m.Sync(entries, ids, snap)
	tb = entries[0].(*block.ToolBlock)
	assert.True(t, tb.Expanded, "a user toggle outlives the patch")
	assert.Equal(t, "x.go, y.go", tb.Detail)
}
