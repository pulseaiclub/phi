package job_test

import (
	"context"
	"errors"
	"iter"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/job/jobtest"
)

func newMgr(t *testing.T, runner job.Runner, root string, opts ...job.Option) *job.Manager {
	t.Helper()
	m, err := job.New(root, runner, opts...)
	require.NoError(t, err)
	t.Cleanup(func() {
		// t.Context is canceled before cleanup; Close must still wait for job writes.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		require.NoError(t, m.Close(ctx))
	})
	return m
}

type memoryStore struct {
	mu      sync.Mutex
	metas   map[string]job.Meta
	results map[string]string
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		metas:   make(map[string]job.Meta),
		results: make(map[string]string),
	}
}

func (s *memoryStore) Create(meta job.Meta) (job.Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metas[meta.ID] = meta
	return meta, nil
}

func (s *memoryStore) Save(meta job.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metas[meta.ID] = meta
	return nil
}

func (s *memoryStore) Load(id string) (job.Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	meta, ok := s.metas[id]
	if !ok {
		return job.Meta{}, job.ErrNotFound
	}
	return meta, nil
}

func (*memoryStore) AppendEvent(string, string) error { return nil }

func (*memoryStore) ReadEvents(string, int) ([]job.LogEvent, error) { return nil, nil }

func (s *memoryStore) WriteResult(id, summary string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[id] = summary
	return nil
}

func (s *memoryStore) ReadResult(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.results[id], nil
}

func (*memoryStore) ListIDs() ([]string, error) { return nil, nil }

func TestManagerTerminalCallbackSurvivesFullBuffer(t *testing.T) {
	terminals := make(chan job.Progress, 1)
	m := newMgr(t, jobtest.Func(func(_ context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		return func(yield func(job.Event, error) bool) {
			progress := func(detail string) job.Event {
				return job.Event{
					Kind:     job.EventProgress,
					Progress: job.Progress{Name: "read", Status: "done", Detail: detail},
				}
			}
			yield(progress("first"), nil)
			yield(progress("second"), nil)
			jobtest.Done("", errors.New("LLM API error (401): invalid API key"))(yield)
		}
	}), t.TempDir(), job.WithSubscribeBufferSize(1), job.WithOnTerminal(func(p job.Progress) {
		terminals <- p
	}))
	sub := m.Subscribe()
	defer sub.Cancel()

	info, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "fail", ParentToolUseID: "call-1"})
	require.NoError(t, err)
	res, err := m.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	require.Equal(t, job.StatusFailed, res.Info.Status)

	terminal := <-terminals
	assert.Equal(t, info.ID, terminal.JobID)
	assert.Equal(t, "call-1", terminal.ParentToolUseID)
	assert.Equal(t, job.StatusFailed, terminal.JobStatus)
	assert.Contains(t, terminal.Error, "LLM API error (401)")
	assert.Empty(t, terminal.Status, "job completion is not a child tool row")
	assert.False(t, terminal.Time.IsZero())
}

func TestManagerUsesInjectedStore(t *testing.T) {
	store := newMemoryStore()
	m := newMgr(t, jobtest.Completed("from memory", nil), "", job.WithStore(store))

	info, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "p"})
	require.NoError(t, err)
	result, err := m.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	assert.Equal(t, "from memory", result.Summary)
}

func TestSpawnWaitResultOnDisk(t *testing.T) {
	m := newMgr(t, jobtest.Func(func(_ context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		env.Log("step-1")
		return jobtest.Done("hello from "+env.Job.ID, nil)
	}), t.TempDir())

	ctx := t.Context()
	a, err := m.Spawn(ctx, job.SpawnRequest{Prompt: "explore A", Description: "A"})
	require.NoError(t, err)
	b, err := m.Spawn(ctx, job.SpawnRequest{Prompt: "explore B", Description: "B"})
	require.NoError(t, err)

	ra, err := m.Wait(ctx, a.ID)
	require.NoError(t, err)
	rb, err := m.Wait(ctx, b.ID)
	require.NoError(t, err)

	assert.Equal(t, job.StatusCompleted, ra.Info.Status)
	assert.Equal(t, job.StatusCompleted, rb.Info.Status)
	assert.Contains(t, ra.Summary, a.ID)
	assert.Contains(t, rb.Summary, b.ID)

	data, err := os.ReadFile(ra.Info.ResultPath)
	require.NoError(t, err)
	assert.Equal(t, ra.Summary, string(data))

	events, err := m.Log(ctx, a.ID, 0)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(events), 2)
	assert.Equal(t, "step-1", events[1].Message)
}

func TestRoleModelsAreSpawnSnapshots(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	models := make(chan string, 2)
	m := newMgr(t, jobtest.Func(func(_ context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		models <- env.Model.Name
		if env.Job.Description == "first" {
			close(started)
			<-release
		}
		return jobtest.Done("ok", nil)
	}), t.TempDir(), job.WithRoleModels(map[job.Role]core.ModelConfig{
		job.RoleExplore: {Name: "old"},
	}))

	first, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "one", Description: "first"})
	require.NoError(t, err)
	<-started
	m.SetRoleModels(map[job.Role]core.ModelConfig{job.RoleExplore: {Name: "new"}})
	second, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "two", Description: "second"})
	require.NoError(t, err)
	close(release)

	_, err = m.Wait(t.Context(), first.ID)
	require.NoError(t, err)
	_, err = m.Wait(t.Context(), second.ID)
	require.NoError(t, err)
	assert.Equal(t, "old", <-models)
	assert.Equal(t, "new", <-models)
}

func TestCancelStopsRunner(t *testing.T) {
	started := make(chan struct{})
	m := newMgr(t, jobtest.Func(func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		close(started)
		<-ctx.Done()
		return jobtest.Done("", ctx.Err())
	}), t.TempDir())

	ctx := t.Context()
	info, err := m.Spawn(ctx, job.SpawnRequest{Prompt: "long"})
	require.NoError(t, err)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		require.Fail(t, "runner did not start")
	}

	require.NoError(t, m.Cancel(ctx, info.ID))
	res, err := m.Wait(ctx, info.ID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusCancelled, res.Info.Status)
}

func TestRequestCancelDoesNotWaitForRunner(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	m := newMgr(t, jobtest.Func(func(_ context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		close(started)
		<-release
		return jobtest.Done("done", nil)
	}), t.TempDir())

	info, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "slow cleanup"})
	require.NoError(t, err)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		require.Fail(t, "runner did not start")
	}

	cancelDone := make(chan error, 1)
	go func() {
		cancelDone <- m.RequestCancel(t.Context(), info.ID)
	}()
	select {
	case err := <-cancelDone:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "RequestCancel waited for runner to exit")
	}

	close(release)
	res, err := m.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusCancelled, res.Info.Status)
}

func TestSpawnTimeoutIsTimedOut(t *testing.T) {
	m := newMgr(t, jobtest.Func(func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		<-ctx.Done()
		return jobtest.Done("", ctx.Err())
	}), t.TempDir())

	info, err := m.Spawn(t.Context(), job.SpawnRequest{
		Prompt:  "slow",
		Timeout: 50 * time.Millisecond,
	})
	require.NoError(t, err)

	res, err := m.Wait(t.Context(), info.ID)
	require.NoError(t, err)
	assert.Equal(t, job.StatusTimedOut, res.Info.Status)
}

func TestDefaultConcurrencyLimitForNonpositiveOptions(t *testing.T) {
	tests := []struct {
		name string
		opts []job.Option
	}{
		{name: "default"},
		{name: "zero", opts: []job.Option{job.WithMaxConcurrent(0)}},
		{name: "negative", opts: []job.Option{job.WithMaxConcurrent(-1)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				block := make(chan struct{})
				started := make(chan struct{}, 5)
				m := newMgr(t, jobtest.Func(func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
					started <- struct{}{}
					select {
					case <-block:
						return jobtest.Done("ok", nil)
					case <-ctx.Done():
						return jobtest.Done("", ctx.Err())
					}
				}), t.TempDir(), tt.opts...)
				assert.Equal(t, 4, m.MaxConcurrent())
				for range 5 {
					_, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "queued"})
					require.NoError(t, err)
				}
				for range 4 {
					<-started
				}
				synctest.Wait()
				assert.Empty(t, started, "only four runners may start while the block is open")
				assert.Equal(t, 5, m.LiveCount())
				close(block)
			})
		})
	}
}

func TestSubscribeBufferSizeOption(t *testing.T) {
	tests := []struct {
		name string
		size int
	}{
		{name: "configured", size: 3},
		{name: "zero uses default", size: 0},
		{name: "negative uses default", size: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMgr(t, jobtest.Completed("ok", nil), t.TempDir(), job.WithSubscribeBufferSize(tt.size))

			sub := m.Subscribe()
			defer sub.Cancel()
			want := tt.size
			if want <= 0 {
				want = 64
			}
			assert.Equal(t, want, cap(sub.Updates))
		})
	}
}

func TestConcurrencyQueueIsFIFO(t *testing.T) {
	started := make(chan string, 3)
	release := make(chan struct{})
	m := newMgr(t, jobtest.Func(func(ctx context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
		started <- env.Job.Prompt
		select {
		case <-release:
			return jobtest.Done(env.Job.Prompt, nil)
		case <-ctx.Done():
			return jobtest.Done("", ctx.Err())
		}
	}), t.TempDir(), job.WithMaxConcurrent(1))

	ctx := t.Context()
	first, err := m.Spawn(ctx, job.SpawnRequest{Prompt: "first"})
	require.NoError(t, err)
	second, err := m.Spawn(ctx, job.SpawnRequest{Prompt: "second"})
	require.NoError(t, err)
	third, err := m.Spawn(ctx, job.SpawnRequest{Prompt: "third"})
	require.NoError(t, err)

	require.Equal(t, job.StatusStarting, second.Status)
	require.Equal(t, job.StatusStarting, third.Status)
	require.Equal(t, "first", <-started)
	close(release)
	require.NoError(t, func() error { _, err := m.Wait(ctx, first.ID); return err }())
	require.Equal(t, "second", <-started)
	require.Equal(t, "third", <-started)
	require.NoError(t, func() error { _, err := m.Wait(ctx, second.ID); return err }())
	require.NoError(t, func() error { _, err := m.Wait(ctx, third.ID); return err }())
}

func TestMetaPersisted(t *testing.T) {
	root := t.TempDir()
	m := newMgr(t, jobtest.Completed("summary", nil), root)

	info, err := m.Spawn(t.Context(), job.SpawnRequest{
		Prompt:   "p",
		ParentID: "sess-1",
		WorkDir:  "/tmp/ws",
	})
	require.NoError(t, err)
	_, err = m.Wait(t.Context(), info.ID)
	require.NoError(t, err)

	metaPath := filepath.Join(root, info.ID, "meta.json")
	data, err := os.ReadFile(metaPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"parent_id": "sess-1"`)
	assert.Contains(t, string(data), `"status": "completed"`)
}

func TestRecoverStaleJobsOnNew(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "job_zombie")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	// strconv.Quote so Windows paths with backslashes remain valid JSON.
	meta := `{
  "id": "job_zombie",
  "prompt": "left over",
  "status": "running",
  "created_at": "2026-01-01T00:00:00Z",
  "dir": ` + strconv.Quote(dir) + `,
  "result_path": ` + strconv.Quote(filepath.Join(dir, "result.md")) + `,
  "events_path": ` + strconv.Quote(filepath.Join(dir, "events.jsonl")) + `
}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "events.jsonl"), nil, 0o644))

	m := newMgr(t, jobtest.Completed("ok", nil), root)

	info, err := m.Get(t.Context(), "job_zombie")
	require.NoError(t, err)
	assert.Equal(t, job.StatusFailed, info.Status)
	assert.Contains(t, info.Error, "interrupted")

	res, err := m.Wait(t.Context(), "job_zombie")
	require.NoError(t, err)
	assert.Equal(t, job.StatusFailed, res.Info.Status)
}

func TestRecoverIgnoreLeavesStale(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "job_zombie")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	meta := `{
  "id": "job_zombie",
  "prompt": "left over",
  "status": "running",
  "created_at": "2026-01-01T00:00:00Z",
  "dir": ` + strconv.Quote(dir) + `
}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644))

	m, err := job.New(root, jobtest.Completed("ok", nil), job.WithRecovery(job.RecoverIgnore))

	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Close(t.Context()) })

	info, err := m.Get(t.Context(), "job_zombie")
	require.NoError(t, err)
	assert.Equal(t, job.StatusRunning, info.Status)
}

func TestSubscribeProgress(t *testing.T) {
	m := newMgr(t, jobtest.Func(func(_ context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
		return func(yield func(job.Event, error) bool) {
			progress := func(status string) job.Event {
				return job.Event{Kind: job.EventProgress, Progress: job.Progress{
					ToolUseID: "child-1",
					Name:      "read",
					Status:    status,
					Detail:    "foo.go",
				}}
			}
			yield(progress("in-progress"), nil)
			yield(progress("done"), nil)
			jobtest.Done("done", nil)(yield)
		}
	}), t.TempDir())

	sub := m.Subscribe()
	defer sub.Cancel()

	info, err := m.Spawn(t.Context(), job.SpawnRequest{
		Prompt:          "p",
		ParentToolUseID: "parent-tool-1",
	})
	require.NoError(t, err)

	var got []job.Progress
	deadline := time.After(2 * time.Second)
	for len(got) < 2 {
		select {
		case p := <-sub.Updates:
			got = append(got, p)
		case <-sub.Done:
			require.FailNow(t, "subscription ended before events arrived")
		case <-deadline:
			require.Failf(t, "timeout", "got %d events", len(got))
		}
	}
	assert.Equal(t, info.ID, got[0].JobID)
	assert.Equal(t, "parent-tool-1", got[0].ParentToolUseID)
	assert.Equal(t, "read", got[0].Name)
	assert.Equal(t, "in-progress", got[0].Status)
	assert.Equal(t, "done", got[1].Status)

	_, err = m.Wait(t.Context(), info.ID)
	require.NoError(t, err)
}

func TestSubscribeCancelAfterClose(t *testing.T) {
	m := newMgr(t, jobtest.Completed("ok", nil), t.TempDir())

	sub := m.Subscribe()
	require.NoError(t, m.Close(t.Context()))
	// Must be a no-op: Manager.Close already signaled Done.
	sub.Cancel()
}

// TestEmitProgressCancelRace is a regression test for a send-on-closed-channel
// panic: emitProgress used to clone the subscriber list under the lock and send
// outside it, racing with cancel/Close which close the channel. With the fix,
// sends and closes are mutually exclusive under m.mu. Without it, this test
// crashes the test binary with "panic: send on closed channel".
func TestEmitProgressCancelRace(t *testing.T) {
	for range 200 {
		m := newMgr(t, jobtest.Func(func(ctx context.Context, _ job.RunEnv) iter.Seq2[job.Event, error] {
			return func(yield func(job.Event, error) bool) {
				progress := job.Event{
					Kind:     job.EventProgress,
					Progress: job.Progress{Name: "read", Status: "in-progress", Detail: "x"},
				}
				for ctx.Err() == nil {
					yield(progress, nil)
				}
				jobtest.Done("", ctx.Err())(yield)
			}
		}), t.TempDir())

		sub := m.Subscribe()
		go func() {
			for {
				select {
				case <-sub.Updates:
				case <-sub.Done:
					return
				}
			}
		}()
		_, err := m.Spawn(t.Context(), job.SpawnRequest{Prompt: "p"})
		require.NoError(t, err)
		time.Sleep(500 * time.Microsecond) // let the runner start emitting
		sub.Cancel()                       // unsubscribes mid-emit; must never panic
		require.NoError(t, m.Close(t.Context()))
	}
}
