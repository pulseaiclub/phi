package agenttool_test

import (
	"context"
	"encoding/json"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/job/jobtest"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func newAgentTestRegistry(t *testing.T, runner jobtest.Func) (*job.Manager, tooldef.Registry) {
	t.Helper()
	mgr, err := job.New(t.TempDir(), runner)
	require.NoError(t, err)
	t.Cleanup(func() { _ = mgr.Close(t.Context()) })
	reg := tooldef.NewRegistry(agenttool.AgentTools(
		agenttool.WithManager(mgr),
		agenttool.WithParentID(func() string { return "parent-1" }),
		agenttool.WithCatalog([]agenttool.RoleInfo{
			{Name: "explore", Description: "recon"},
			{Name: "review", Description: "checks"},
			{Name: "worker", Description: "implements"},
			{Name: "planner", Description: "plans"},
		}),
	))
	return mgr, reg
}

func TestAgentSpawnDescriptionDefinesCompletePromptContract(t *testing.T) {
	_, reg := newAgentTestRegistry(t, jobtest.Completed("done", nil))
	description := reg["agent_spawn"].Definition.Description
	promptDescription := reg["agent_spawn"].Definition.Params.Properties["prompt"].(map[string]any)["description"].(string)
	assert.Contains(t, promptDescription, "observable Acceptance criteria")
	assert.Contains(t, promptDescription, "focused Verification")
	assert.Contains(t, promptDescription, "required final report")

	for _, section := range []string{
		"fresh conversation",
		"Goal",
		"Context",
		"Scope and non-goals",
		"observable acceptance criteria",
		"Verification command or evidence",
		"required final report",
		"concise blocker report",
	} {
		assert.Contains(t, description, section)
	}
}

func TestAgentToolsSpawnUsesConfiguredParent(t *testing.T) {
	cwd := t.TempDir()
	_, reg := newAgentTestRegistry(t, func(_ context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		assert.Equal(t, "parent-1", env.Job.ParentID)
		assert.Equal(t, cwd, env.Job.WorkDir)
		return jobtest.Done("summary-ok", nil)
	})
	require.Contains(t, reg, "agent_spawn")
	assert.NotContains(t, reg["agent_spawn"].Definition.Params.Properties, "workdir")
	require.Contains(t, reg, "agent_wait")
	require.NotContains(t, tooldef.NewRegistry(tools.DefaultTools(nil)), "agent_spawn")

	spawnArgs, _ := json.Marshal(map[string]any{
		"prompt":      "do work",
		"description": "d",
		"parent_id":   "evil",
		"workdir":     t.TempDir(),
	})
	spawnRes, err := reg["agent_spawn"].Run(tooldef.WithCwd(t.Context(), cwd), spawnArgs)
	require.NoError(t, err)
	assert.Contains(t, spawnRes.Content, `"role": "explore"`)

	var spawned struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(spawnRes.Content), &spawned))
	assert.Equal(t, "explore: d", spawnRes.Detail)

	waitArgs, _ := json.Marshal(map[string]any{"job_id": spawned.JobID})
	waitRes, err := reg["agent_wait"].Run(t.Context(), waitArgs)
	require.NoError(t, err)
	assert.Contains(t, waitRes.Content, "summary-ok")
	assert.Contains(t, waitRes.Content, `"status": "completed"`)
	assert.Equal(t, "explore: d", waitRes.Detail)
}

func TestAgentWaitTimeoutDoesNotCancelJob(t *testing.T) {
	mgr, reg := newAgentTestRegistry(t, func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		<-ctx.Done()
		return jobtest.Done("", ctx.Err())
	})

	spawnRes, err := reg["agent_spawn"].Run(t.Context(), json.RawMessage(`{"prompt":"slow"}`))
	require.NoError(t, err)
	var spawned struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(spawnRes.Content), &spawned))

	result, err := reg["agent_wait"].Run(t.Context(), []byte(`{"job_id":"`+spawned.JobID+`","timeout_sec":1}`))
	require.NoError(t, err)
	assert.Contains(t, result.Content, `"status": "running"`)

	got, err := mgr.Get(t.Context(), spawned.JobID)
	require.NoError(t, err)
	assert.False(t, got.Status.Terminal())

	require.NoError(t, mgr.Cancel(t.Context(), spawned.JobID))
}

func TestAgentWaitCancellationCancelsJob(t *testing.T) {
	tests := []struct {
		name       string
		timeoutSec int
	}{
		{name: "without wait timeout", timeoutSec: 0},
		{name: "with wait timeout", timeoutSec: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			started := make(chan struct{})
			cancelled := make(chan struct{})
			mgr, reg := newAgentTestRegistry(t, func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
				close(started)
				<-ctx.Done()
				close(cancelled)
				return jobtest.Done("", ctx.Err())
			})

			spawnRes, err := reg["agent_spawn"].Run(t.Context(), json.RawMessage(`{"prompt":"slow"}`))
			require.NoError(t, err)
			var spawned struct {
				JobID string `json:"job_id"`
			}
			require.NoError(t, json.Unmarshal([]byte(spawnRes.Content), &spawned))

			waitCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			waitArgs, err := json.Marshal(map[string]any{
				"job_id":      spawned.JobID,
				"timeout_sec": tt.timeoutSec,
			})
			require.NoError(t, err)
			waitDone := make(chan error, 1)
			go func() {
				_, waitErr := reg["agent_wait"].Run(waitCtx, waitArgs)
				waitDone <- waitErr
			}()

			select {
			case <-started:
			case <-time.After(2 * time.Second):
				require.FailNow(t, "agent runner did not start")
			}
			cancel()

			select {
			case waitErr := <-waitDone:
				require.ErrorIs(t, waitErr, context.Canceled)
			case <-time.After(2 * time.Second):
				require.FailNow(t, "agent_wait did not return after cancellation")
			}
			select {
			case <-cancelled:
			case <-time.After(2 * time.Second):
				require.FailNow(t, "agent runner was not cancelled")
			}

			result, err := mgr.Wait(t.Context(), spawned.JobID)
			require.NoError(t, err)
			assert.Equal(t, job.StatusCancelled, result.Info.Status)
		})
	}
}

func TestAgentWaitParentDeadlineCancelsJob(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	mgr, reg := newAgentTestRegistry(t, func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return jobtest.Done("", ctx.Err())
	})

	spawnRes, err := reg["agent_spawn"].Run(t.Context(), json.RawMessage(`{"prompt":"slow"}`))
	require.NoError(t, err)
	var spawned struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(spawnRes.Content), &spawned))

	waitCtx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	waitDone := make(chan error, 1)
	go func() {
		_, waitErr := reg["agent_wait"].Run(waitCtx, json.RawMessage(`{"job_id":"`+spawned.JobID+`","timeout_sec":10}`))
		waitDone <- waitErr
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "agent runner did not start")
	}
	select {
	case waitErr := <-waitDone:
		require.ErrorIs(t, waitErr, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "agent_wait did not return after parent deadline")
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "agent runner was not cancelled after parent deadline")
	}

	result, err := mgr.Wait(t.Context(), spawned.JobID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusCancelled, result.Info.Status)
}

func TestAgentWaitPreservesFullSummary(t *testing.T) {
	// Important conclusions can appear after the former 12,000-byte cutoff.
	summary := strings.Repeat("分析结果：保留完整上下文。\n", 2000) + "Final conclusion: fix the root cause.\n"
	_, reg := newAgentTestRegistry(t, jobtest.Completed(summary, nil))
	spawnRes, err := reg["agent_spawn"].Run(t.Context(), json.RawMessage(`{"prompt":"investigate"}`))
	require.NoError(t, err)
	var spawned struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(spawnRes.Content), &spawned))
	waitArgs, err := json.Marshal(map[string]any{"job_id": spawned.JobID})
	require.NoError(t, err)
	res, err := reg["agent_wait"].Run(t.Context(), waitArgs)
	require.NoError(t, err)
	var out struct {
		Status  string `json:"status"`
		Summary string `json:"summary"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Content), &out))
	assert.Equal(t, "completed", out.Status)
	assert.Equal(t, summary, out.Summary)
	assert.Equal(t, res.Content, res.Output)
	assert.Equal(t, strings.TrimSpace(summary), agenttool.ParseAgentResult(res.Output).RenderableSummary())
}

func TestAgentToolsSpawnRoleWorker(t *testing.T) {
	_, reg := newAgentTestRegistry(t, func(_ context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		assert.Equal(t, job.RoleWorker, env.Job.Role)
		return jobtest.Done("done", nil)
	})
	raw, _ := json.Marshal(map[string]any{
		"prompt": "implement x",
		"role":   "worker",
	})
	assert.Equal(t, "worker: implement x", reg["agent_spawn"].DetailFromArgs(raw))

	res, err := reg["agent_spawn"].Run(t.Context(), raw)
	require.NoError(t, err)
	assert.Contains(t, res.Content, `"role": "worker"`)

	var spawned struct {
		JobID string `json:"job_id"`
		Label string `json:"label"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Content), &spawned))
	require.NotEmpty(t, spawned.JobID)
	// The row keeps the caller's label; a finished job must not title itself
	// with its job id.
	assert.Equal(t, "worker: implement x", res.Detail)
	assert.Equal(t, "worker: implement x", spawned.Label)
	assert.NotContains(t, res.Detail, spawned.JobID)

	waitArgs, _ := json.Marshal(map[string]any{"job_id": spawned.JobID})
	waitRes, err := reg["agent_wait"].Run(t.Context(), waitArgs)
	require.NoError(t, err)
	assert.Contains(t, waitRes.Content, `"status": "completed"`)
	assert.Equal(t, "worker: implement x", waitRes.Detail)
}

func TestAgentSpawnDetailAlwaysIncludesRole(t *testing.T) {
	_, reg := newAgentTestRegistry(t, jobtest.Completed("x", nil))
	detail := reg["agent_spawn"].DetailFromArgs
	require.NotNil(t, detail)

	assert.Equal(t, "explore: find auth", detail([]byte(`{"prompt":"p","description":"find auth"}`)))
	assert.Equal(t, "explore: do the thing", detail([]byte(`{"prompt":"do the thing"}`)))
	assert.Equal(t, "review: check diff", detail([]byte(`{"prompt":"p","description":"check diff","role":"review"}`)))
	// Multi-line prompts collapse: the label has to stay one TUI row.
	assert.Equal(t, "explore: find the auth config",
		detail([]byte(`{"prompt":"find the\n   auth config"}`)))
}

func TestAgentToolsSpawnBadRole(t *testing.T) {
	_, reg := newAgentTestRegistry(t, jobtest.Completed("x", nil))
	raw, _ := json.Marshal(map[string]any{"prompt": "x", "role": "nope"})
	_, err := reg["agent_spawn"].Run(t.Context(), raw)
	require.ErrorContains(t, err, "available: explore, review, worker, planner")
}

func TestAgentToolsSpawnCustomRole(t *testing.T) {
	_, reg := newAgentTestRegistry(t, func(_ context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		assert.Equal(t, job.Role("planner"), env.Job.Role)
		return jobtest.Done("planned", nil)
	})
	raw, _ := json.Marshal(map[string]any{"prompt": "x", "role": "planner"})
	res, err := reg["agent_spawn"].Run(t.Context(), raw)
	require.NoError(t, err)
	assert.Contains(t, res.Content, `"role": "planner"`)

	var spawned struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Content), &spawned))
	waitArgs, _ := json.Marshal(map[string]any{"job_id": spawned.JobID})
	_, err = reg["agent_wait"].Run(t.Context(), waitArgs)
	require.NoError(t, err)
}

func TestDefaultToolsExcludeAgent(t *testing.T) {
	for _, tool := range tools.DefaultTools(nil) {
		assert.NotContains(t, tool.Definition.Name, "agent_")
	}
}

func TestAgentToolsDualSpawnWaitKeepsTranscriptsInJobLog(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]bool{}
	mgr, reg := newAgentTestRegistry(t, func(_ context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		mu.Lock()
		seen[env.Job.Description] = true
		mu.Unlock()
		env.Log(strings.Repeat("child-trace-line\n", 200))
		return jobtest.Done("summary:"+env.Job.Description, nil)
	})

	spawn := func(desc string) string {
		raw, _ := json.Marshal(map[string]any{"prompt": "p-" + desc, "description": desc})
		res, err := reg["agent_spawn"].Run(t.Context(), raw)
		require.NoError(t, err)
		var out struct {
			JobID string `json:"job_id"`
		}
		require.NoError(t, json.Unmarshal([]byte(res.Content), &out))
		return out.JobID
	}

	idA := spawn("A")
	idB := spawn("B")
	require.NotEqual(t, idA, idB)

	wait := func(id string) string {
		raw, _ := json.Marshal(map[string]any{"job_id": id})
		res, err := reg["agent_wait"].Run(t.Context(), raw)
		require.NoError(t, err)
		var out struct {
			Status  string `json:"status"`
			Summary string `json:"summary"`
		}
		require.NoError(t, json.Unmarshal([]byte(res.Content), &out))
		assert.Equal(t, "completed", out.Status)
		return out.Summary
	}

	sumA := wait(idA)
	sumB := wait(idB)
	assert.Equal(t, "summary:A", sumA)
	assert.Equal(t, "summary:B", sumB)
	assert.True(t, seen["A"] && seen["B"])

	// Parent tool payload stays small despite huge child logs on disk.
	assert.Less(t, len(sumA)+len(sumB), 200)
	events, err := mgr.Log(t.Context(), idA, 0)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	var sb strings.Builder
	for _, ev := range events {
		sb.WriteString(ev.Message)
	}
	joined := sb.String()
	assert.Contains(t, joined, "child-trace-line")
	assert.Greater(t, len(joined), 1000) // bulky transcript stayed in job log, not parent summary
}

func TestChildToolsExcludeAgentAndWriteTools(t *testing.T) {
	exploreSpec, err := agent.SpecForRole(job.RoleExplore, nil, nil)
	require.NoError(t, err)
	for _, tool := range exploreSpec.Tools {
		assert.NotEqual(t, "agent_spawn", tool.Definition.Name)
		assert.False(t, strings.HasPrefix(tool.Definition.Name, "agent_"))
		assert.NotEqual(t, "write", tool.Definition.Name)
		assert.NotEqual(t, "edit", tool.Definition.Name)
	}
}

func TestParseAgentResultSummary(t *testing.T) {
	out := `{
  "job_id": "job_1",
  "status": "completed",
  "error": "",
  "summary": "## Findings\n\n- ok\n"
}`
	r := agenttool.ParseAgentResult(out)
	require.True(t, r.OK)
	require.Equal(t, "job_1", r.JobID)
	require.Equal(t, "completed", r.Status)
	require.Equal(t, "## Findings\n\n- ok", r.RenderableSummary())
}

func TestParseAgentResultRunningNoSummary(t *testing.T) {
	r := agenttool.ParseAgentResult(`{"job_id":"j","status":"running"}`)
	require.True(t, r.OK)
	require.Empty(t, r.RenderableSummary())
}

func TestParseAgentResultRejectsPlain(t *testing.T) {
	assert.False(t, agenttool.ParseAgentResult("hello").OK, "expected reject")
}
