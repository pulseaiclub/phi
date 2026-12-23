package job

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
)

// Option configures a [Manager] at construction.
type Option func(*managerConfig)

type managerConfig struct {
	maxConcurrent      int
	progressBufferSize int
	roleModels         map[Role]core.ModelConfig
	recovery           RecoveryMode
	onTerminal         func(Progress)
	store              Store
}

// WithMaxConcurrent limits simultaneous jobs. Non-positive limits use the default of 4.
func WithMaxConcurrent(limit int) Option {
	return func(c *managerConfig) { c.maxConcurrent = limit }
}

// WithSubscribeBufferSize sets the buffer size for progress subscriptions. Non-positive sizes use the default of 64.
func WithSubscribeBufferSize(size int) Option {
	return func(c *managerConfig) { c.progressBufferSize = size }
}

// WithRoleModels sets the initial models for child jobs.
func WithRoleModels(models map[Role]core.ModelConfig) Option {
	return func(c *managerConfig) { c.roleModels = models }
}

// WithRecovery selects how New handles non-terminal jobs left on disk.
func WithRecovery(mode RecoveryMode) Option {
	return func(c *managerConfig) { c.recovery = mode }
}

// WithOnTerminal registers a reliable terminal-state callback. It runs after
// the job metadata is terminal and the live job has been removed.
func WithOnTerminal(fn func(Progress)) Option {
	return func(c *managerConfig) { c.onTerminal = fn }
}

// WithStore replaces the default filesystem-backed job store.
func WithStore(store Store) Option {
	return func(c *managerConfig) { c.store = store }
}

// Manager owns in-process job lifecycles and a disk store.
type Manager struct {
	store              Store
	runner             Runner
	maxConcurrent      int
	progressBufferSize int
	onTerminal         func(Progress)

	mu         sync.Mutex
	roleModels map[Role]core.ModelConfig
	closed     bool
	active     int
	queue      []*liveJob
	jobs       map[string]*liveJob
	// subs is a copy-on-write subscriber snapshot. emitProgress reads it
	// without a lock on the hot path; Subscribe / cancel / Close swap in new
	// snapshots under m.mu (cold paths). The Progress channels are never
	// closed by the manager — unsubscribe signals Done instead — so a send
	// can structurally never race a close.
	subs atomic.Pointer[[]*subscriber]
}

type liveJob struct {
	meta            Meta
	parentToolUseID string
	model           core.ModelConfig
	cancel          context.CancelFunc
	done            chan struct{}
	queued          bool
	timeout         time.Duration
	runContext      context.Context
}

// subscriber is one progress feed. Updates is buffered; a slow consumer may
// miss events. Done closes on unsubscribe / Close; the manager never closes
// Updates. doneClosed arbitrates between cancel and Close so exactly one of
// them closes done.
type subscriber struct {
	ch         chan Progress
	done       chan struct{}
	doneClosed atomic.Bool
}

// Subscription is a live progress feed for one consumer.
type Subscription struct {
	// Updates receives structured tool progress while the job runs. Buffered;
	// events may be dropped when the consumer is slower than the producers.
	Updates <-chan Progress
	// Done closes when the subscription ends (Cancel or Manager.Close).
	Done <-chan struct{}

	cancel func()
}

// Cancel ends the subscription. Idempotent, safe after Manager.Close.
func (s *Subscription) Cancel() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

// New creates a Manager for the given jobs directory and runner.
//
// By default ([RecoverMarkFailed]), leftover starting/running jobs on disk are
// marked failed so a process restart does not leave Wait/Cancel zombies.
func New(root string, runner Runner, opts ...Option) (*Manager, error) {
	if runner == nil {
		return nil, fmt.Errorf("%w: Runner is required", ErrInvalid)
	}
	var cfg managerConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.maxConcurrent <= 0 {
		cfg.maxConcurrent = 4
	}
	if cfg.progressBufferSize <= 0 {
		cfg.progressBufferSize = 64
	}
	if cfg.store == nil {
		var err error
		cfg.store, err = newFileStore(root)
		if err != nil {
			return nil, err
		}
	}
	m := &Manager{
		store:              cfg.store,
		runner:             runner,
		maxConcurrent:      cfg.maxConcurrent,
		progressBufferSize: cfg.progressBufferSize,
		onTerminal:         cfg.onTerminal,
		roleModels:         maps.Clone(cfg.roleModels),
		jobs:               make(map[string]*liveJob),
	}
	if cfg.recovery != RecoverIgnore {
		if err := m.recoverStale(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Manager) recoverStale() error {
	ids, err := m.store.ListIDs()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, id := range ids {
		meta, err := m.store.Load(id)
		if err != nil {
			// Unreadable job dir: skip it; recovery must not fail startup
			// over one corrupt job.
			continue
		}
		if meta.Status.Terminal() {
			continue
		}
		meta.Status = StatusFailed
		meta.FinishedAt = now
		meta.Error = "interrupted: process restarted before job finished"
		if err := m.store.Save(meta); err != nil {
			return fmt.Errorf("job: recover %s: %w", id, err)
		}
		// Best-effort: the status fix above is already persisted.
		_ = m.store.AppendEvent(id, "recovered: marked failed after restart")
	}
	return nil
}

// persistMeta returns the store error so terminal paths can keep an in-memory
// result discoverable when the disk copy cannot be updated.
func (m *Manager) persistMeta(meta Meta) error {
	return m.store.Save(meta)
}

// persistEvent is best-effort: events.jsonl is a debug audit log.
func (m *Manager) persistEvent(meta Meta, msg string) {
	_ = m.store.AppendEvent(meta.ID, msg)
}

// SetRoleModels replaces the models used by future jobs.
// Configs and their nested values must be treated as immutable after this call.
func (m *Manager) SetRoleModels(models map[Role]core.ModelConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roleModels = maps.Clone(models)
}

// Spawn accepts a job immediately. Jobs beyond MaxConcurrent wait in FIFO order
// and keep StatusStarting until a worker slot is available.
func (m *Manager) Spawn(ctx context.Context, req SpawnRequest) (Info, error) {
	if err := req.validate(); err != nil {
		return Info{}, err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Info{}, ErrClosed
	}
	role := NormalizeRole(string(req.Role))
	model, ok := m.roleModels[role]
	if !ok {
		// Custom roles have no configured entry; they run on the explore
		// slot's model (the parent model unless that role was overridden).
		model = m.roleModels[RoleExplore]
	}
	m.mu.Unlock()

	id, err := newJobID()
	if err != nil {
		return Info{}, err
	}
	now := time.Now().UTC()
	meta := Meta{
		ID:          id,
		ParentID:    req.ParentID,
		Role:        NormalizeRole(string(req.Role)),
		Prompt:      req.Prompt,
		Description: req.Description,
		WorkDir:     req.WorkDir,
		Status:      StatusStarting,
		CreatedAt:   now,
	}
	meta, err = m.store.Create(meta)
	if err != nil {
		return Info{}, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	// Parent ctx cancel does not kill the job (jobs outlive a single tool call);
	// callers use Cancel. Still respect if Spawn itself is aborted before start.
	if err := ctx.Err(); err != nil {
		cancel()
		meta.Status = StatusCancelled
		meta.FinishedAt = time.Now().UTC()
		meta.Error = err.Error()
		_ = m.persistMeta(meta)
		return Info{}, err
	}

	lj := &liveJob{
		meta:            meta,
		parentToolUseID: req.ParentToolUseID,
		model:           model,
		cancel:          cancel,
		done:            make(chan struct{}),
		queued:          true,
		timeout:         req.Timeout,
		runContext:      runCtx,
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		meta.Status = StatusCancelled
		meta.FinishedAt = time.Now().UTC()
		meta.Error = ErrClosed.Error()
		_ = m.persistMeta(meta)
		return Info{}, ErrClosed
	}
	m.jobs[id] = lj
	m.queue = append(m.queue, lj)
	m.mu.Unlock()

	m.dispatch()
	return Info{Meta: meta}, nil
}

func (m *Manager) run(ctx context.Context, lj *liveJob) {
	defer close(lj.done)
	defer m.releaseSlot()

	meta := lj.meta
	meta.Status = StatusRunning
	meta.StartedAt = time.Now().UTC()
	_ = m.persistMeta(meta)
	m.setLiveMeta(meta)
	m.persistEvent(meta, "running")

	env := RunEnv{
		Job:   meta,
		Model: lj.model,
		Log: func(message string) {
			m.persistEvent(meta, message)
		},
	}

	// Consume the run stream: fan progress out to subscribers, remember the
	// terminal summary (also the partial snapshot of a failed run).
	var (
		summary string
		runErr  error
	)
	for ev, err := range m.runner.Run(ctx, env) {
		if err != nil {
			runErr = err
			if ev.Kind == EventDone {
				summary = ev.Summary
			}
			break
		}
		switch ev.Kind {
		case EventProgress:
			p := ev.Progress
			p.JobID = meta.ID
			if p.ParentToolUseID == "" {
				p.ParentToolUseID = lj.parentToolUseID
			}
			if p.Time.IsZero() {
				p.Time = time.Now().UTC()
			}
			m.emitProgress(p)
		case EventDone:
			summary = ev.Summary
		}
	}

	meta.FinishedAt = time.Now().UTC()

	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		meta.Status = StatusTimedOut
		if runErr != nil {
			meta.Error = runErr.Error()
		} else {
			meta.Error = ctx.Err().Error()
		}
		m.persistEvent(meta, "timed_out: "+meta.Error)
	case errors.Is(ctx.Err(), context.Canceled):
		meta.Status = StatusCancelled
		if runErr != nil {
			meta.Error = runErr.Error()
		} else {
			meta.Error = ctx.Err().Error()
		}
		m.persistEvent(meta, "cancelled: "+meta.Error)
	case runErr != nil:
		meta.Status = StatusFailed
		meta.Error = runErr.Error()
		m.persistEvent(meta, "failed: "+meta.Error)
	default:
		meta.Status = StatusCompleted
		m.persistEvent(meta, "completed")
	}

	if summary != "" {
		if werr := m.store.WriteResult(meta.ID, summary); werr != nil {
			// A completed job without a readable result.md is failed; for
			// already-failed runs the original error matters more.
			if meta.Status == StatusCompleted {
				meta.Status = StatusFailed
				meta.Error = "failed to write result.md: " + werr.Error()
				m.persistEvent(meta, "failed: "+meta.Error)
			}
		}
	}

	_ = m.persistMeta(meta)
	m.setLiveMeta(meta)

	m.mu.Lock()
	delete(m.jobs, meta.ID)
	m.mu.Unlock()

	if m.onTerminal != nil {
		m.onTerminal(Progress{
			JobID: meta.ID, ParentToolUseID: lj.parentToolUseID,
			JobStatus: meta.Status, Result: summary, Error: meta.Error, Time: time.Now().UTC(),
		})
	}
}

func (m *Manager) setLiveMeta(meta Meta) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lj, ok := m.jobs[meta.ID]; ok {
		lj.meta = meta
	}
}

// Get returns one job by id.
func (m *Manager) Get(ctx context.Context, id string) (Info, error) {
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	return m.loadInfo(id)
}

func (m *Manager) loadInfo(id string) (Info, error) {
	m.mu.Lock()
	if lj, ok := m.jobs[id]; ok {
		meta := lj.meta
		m.mu.Unlock()
		return Info{Meta: meta}, nil
	}
	m.mu.Unlock()
	meta, err := m.store.Load(id)
	if err != nil {
		return Info{}, err
	}
	return Info{Meta: meta}, nil
}

// Wait blocks until the job reaches a terminal status or ctx is done.
//
// A Wait timeout (ctx deadline) does not cancel the job; use [Manager.Cancel].
func (m *Manager) Wait(ctx context.Context, id string) (WaitResult, error) {
	for {
		info, err := m.loadInfo(id)
		if err != nil {
			return WaitResult{}, err
		}
		if info.Status.Terminal() {
			summary, _ := m.store.ReadResult(info.ID)
			return WaitResult{Info: info, Summary: summary}, nil
		}

		m.mu.Lock()
		lj, ok := m.jobs[id]
		var done <-chan struct{}
		if ok {
			done = lj.done
		}
		m.mu.Unlock()

		if !ok {
			info, err = m.loadInfo(id)
			if err != nil {
				return WaitResult{}, err
			}
			if info.Status.Terminal() {
				summary, _ := m.store.ReadResult(info.ID)
				return WaitResult{Info: info, Summary: summary}, nil
			}
			return WaitResult{}, fmt.Errorf("%w: %s disappeared while non-terminal", ErrNotFound, id)
		}

		select {
		case <-ctx.Done():
			return WaitResult{}, fmt.Errorf("%w: %w", ErrWaitTimeout, ctx.Err())
		case <-done:
		}
	}
}

// Log returns the last limit log events (0 = all).
func (m *Manager) Log(ctx context.Context, id string, limit int) ([]LogEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := m.loadInfo(id)
	if err != nil {
		return nil, err
	}
	return m.store.ReadEvents(info.ID, limit)
}

// RequestCancel requests cancellation of a running/starting job without
// waiting for the runner to return. A queued job is removed from the FIFO queue
// and becomes terminal immediately.
func (m *Manager) RequestCancel(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	lj, ok := m.jobs[id]
	queued := ok && lj.queued
	m.mu.Unlock()
	if !ok {
		info, err := m.loadInfo(id)
		if err != nil {
			return err
		}
		if info.Status.Terminal() {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrNotRunning, id)
	}
	if queued && m.cancelQueued(lj) {
		return nil
	}
	lj.cancel()
	return nil
}

// Cancel requests cancellation of a running/starting job.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	if err := m.RequestCancel(ctx, id); err != nil {
		return err
	}
	m.mu.Lock()
	lj, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	select {
	case <-lj.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close cancels all live jobs and waits for them to exit.
func (m *Manager) Close(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	queued := slices.Clone(m.queue)
	m.queue = nil
	for _, lj := range queued {
		lj.queued = false
	}
	lives := make([]*liveJob, 0, len(m.jobs)-len(queued))
	queuedIDs := make(map[string]struct{}, len(queued))
	for _, lj := range queued {
		queuedIDs[lj.meta.ID] = struct{}{}
	}
	for id, lj := range m.jobs {
		if _, ok := queuedIDs[id]; ok {
			continue
		}
		lives = append(lives, lj)
		lj.cancel()
	}
	// End every subscription: drop the snapshot so later emits cannot reach
	// these channels and signal Done so consumers exit. The Progress channels
	// themselves stay open forever — never close a channel a lock-free sender
	// may still target.
	for _, s := range m.subsSnapshot() {
		if s.doneClosed.CompareAndSwap(false, true) {
			close(s.done)
		}
	}
	m.setSubs(nil)
	m.mu.Unlock()

	if len(queued) > 0 {
		queuedDone := make(chan struct{})
		go func() {
			defer close(queuedDone)
			for _, lj := range queued {
				m.finishQueued(lj)
			}
		}()
		select {
		case <-queuedDone:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	for _, lj := range lives {
		select {
		case <-lj.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Subscribe returns a live progress feed. Updates is buffered, so a slow
// consumer may miss events; read it alongside Done, e.g.:
//
//	sub := m.Subscribe()
//	for {
//		select {
//		case p := <-sub.Updates:
//		case <-sub.Done:
//			return
//		}
//	}
//
// The manager never closes Updates, which is what lets emitProgress stay
// lock-free: a send can never race a close.
func (m *Manager) Subscribe() *Subscription {
	ch := make(chan Progress, m.progressBufferSize)
	sub := &subscriber{ch: ch, done: make(chan struct{})}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		close(sub.done)
		return &Subscription{Updates: ch, Done: sub.done}
	}
	m.setSubs(append(slices.Clone(m.subsSnapshot()), sub))
	m.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			m.mu.Lock()
			old := m.subsSnapshot()
			kept := old[:0:0]
			for _, s := range old {
				if s != sub {
					kept = append(kept, s)
				}
			}
			m.setSubs(kept)
			m.mu.Unlock()
			// Idempotent vs Manager.Close: exactly one of them closes done.
			if sub.doneClosed.CompareAndSwap(false, true) {
				close(sub.done)
			}
		})
	}
	return &Subscription{Updates: ch, Done: sub.done, cancel: cancel}
}

func (m *Manager) subsSnapshot() []*subscriber {
	if subs := m.subs.Load(); subs != nil {
		return *subs
	}
	return nil
}

func (m *Manager) setSubs(next []*subscriber) {
	m.subs.Store(&next)
}

// emitProgress fans one update out to every subscriber. Lock-free: it reads
// the copy-on-write snapshot and never blocks — a slow consumer just loses
// the event, because backpressure on the job goroutine would stall real work.
func (m *Manager) emitProgress(p Progress) {
	for _, s := range m.subsSnapshot() {
		select {
		case s.ch <- p:
		default:
			// drop if subscriber is slow
		}
	}
}

// ParentToolUseID returns the UI correlation id for a live job, if any.
func (m *Manager) ParentToolUseID(jobID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lj, ok := m.jobs[jobID]; ok {
		return lj.parentToolUseID
	}
	return ""
}

// MaxConcurrent exposes the concurrency ceiling.
func (m *Manager) MaxConcurrent() int { return m.maxConcurrent }

// LiveCount returns how many jobs are currently starting/running or queued.
func (m *Manager) LiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.jobs)
}

func (m *Manager) dispatch() {
	var start []*liveJob
	m.mu.Lock()
	for m.active < m.maxConcurrent && len(m.queue) > 0 {
		lj := m.queue[0]
		m.queue[0] = nil
		m.queue = m.queue[1:]
		lj.queued = false
		m.active++
		start = append(start, lj)
	}
	m.mu.Unlock()
	for _, lj := range start {
		ctx := lj.runContext
		cleanup := func() {}
		if lj.timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, lj.timeout)
			cleanup = cancel
		}
		go func(lj *liveJob, ctx context.Context, cleanup context.CancelFunc) {
			defer cleanup()
			m.run(ctx, lj)
		}(lj, ctx, cleanup)
	}
}

func (m *Manager) releaseSlot() {
	m.mu.Lock()
	if m.active > 0 {
		m.active--
	}
	m.mu.Unlock()
	m.dispatch()
}

func (m *Manager) cancelQueued(lj *liveJob) bool {
	m.mu.Lock()
	if !lj.queued {
		m.mu.Unlock()
		return false
	}
	for i, queued := range m.queue {
		if queued != lj {
			continue
		}
		m.queue[i] = nil
		m.queue = append(m.queue[:i], m.queue[i+1:]...)
		lj.queued = false
		m.mu.Unlock()
		go m.finishQueued(lj)
		return true
	}
	m.mu.Unlock()
	return false
}

func (m *Manager) finishQueued(lj *liveJob) {
	lj.cancel()
	meta := lj.meta
	meta.FinishedAt = time.Now().UTC()
	meta.Status = StatusCancelled
	meta.Error = context.Canceled.Error()
	persistErr := m.persistMeta(meta)
	m.persistEvent(meta, "cancelled: "+meta.Error)
	m.setLiveMeta(meta)
	if persistErr == nil {
		m.mu.Lock()
		delete(m.jobs, meta.ID)
		m.mu.Unlock()
	}
	if m.onTerminal != nil {
		m.onTerminal(Progress{
			JobID: meta.ID, ParentToolUseID: lj.parentToolUseID,
			JobStatus: meta.Status, Error: meta.Error, Time: time.Now().UTC(),
		})
	}
	close(lj.done)
}
