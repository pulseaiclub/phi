package loop

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHost records every host call. Wake lands on a timer goroutine, so the
// recording needs the mutex even though Manager itself is UI-confined.
type fakeHost struct {
	mu        sync.Mutex
	wakeSeqs  []int
	lastWake  int
	submitted []string
	toasts    []string
	warns     []string
	busy      bool
	now       time.Time
}

func (f *fakeHost) Wake(seq int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastWake = seq
	f.wakeSeqs = append(f.wakeSeqs, seq)
}

func (f *fakeHost) Submit(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitted = append(f.submitted, text)
}

func (f *fakeHost) Busy() bool { return f.busy }

func (f *fakeHost) Toast(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toasts = append(f.toasts, text)
}

func (f *fakeHost) Warn(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.warns = append(f.warns, text)
}

func (f *fakeHost) lastWarn() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.warns) == 0 {
		return ""
	}
	return f.warns[len(f.warns)-1]
}

func (f *fakeHost) Now() time.Time { return f.now }

func (f *fakeHost) lastToast() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.toasts) == 0 {
		return ""
	}
	return f.toasts[len(f.toasts)-1]
}

var baseTime = time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)

func newTestManager(now time.Time) (*Manager, *fakeHost) {
	h := &fakeHost{now: now}
	return NewManager(h), h
}

// fireAndFinish drives one full iteration against the fake host: tick, run
// bind, run finish. gen must be unique per run, mirroring controller gens.
func fireAndFinish(t *testing.T, m *Manager, h *fakeHost, gen int, final string, failed bool) {
	t.Helper()
	m.HandleTick(m.seq)
	require.NotEmpty(t, h.submitted, "tick should fire the due loop")
	m.RunStarted(gen)
	m.RunFinished(gen, final, failed, false)
}

func startFixed(t *testing.T, m *Manager) {
	t.Helper()
	_, err := m.start(Command{Action: ActionStart, Mode: Fixed, Prompt: "fix the CI", Interval: 5 * time.Minute})
	require.NoError(t, err)
}

func TestStartNoticesAndFiresImmediately(t *testing.T) {
	m, h := newTestManager(baseTime)

	m.Handle(ParseArgs("30m fix the CI"))
	require.Len(t, m.loops, 1)
	assert.Contains(t, h.lastToast(), "Loop L1 started — every 30m")
	assert.Contains(t, h.lastToast(), "/loop stop L1")

	m.HandleTick(m.seq)
	require.Len(t, h.submitted, 1)
	assert.Equal(t, "fix the CI", h.submitted[0])
	assert.True(t, m.loops[0].NextRunAt.IsZero(), "a fired loop is marked running")
	assert.Equal(t, baseTime, m.loops[0].CreatedAt)
}

func TestStartClampedNoteSurfaces(t *testing.T) {
	m, h := newTestManager(baseTime)
	m.Handle(ParseArgs("10s tidy"))
	assert.Contains(t, h.lastToast(), "interval raised to the 30s minimum")
}

func TestStartValidation(t *testing.T) {
	m, h := newTestManager(baseTime)

	m.Handle(Command{Action: ActionStart, Mode: SelfPaced, Prompt: "  "})
	assert.Contains(t, h.lastWarn(), "nothing to loop")

	m.Handle(Command{Action: ActionStart, Mode: SelfPaced, Prompt: "/deploy"})
	assert.Contains(t, h.lastWarn(), "needs an interval")
	assert.Contains(t, h.lastWarn(), "/loop 5m /deploy")
	assert.Empty(t, m.loops)

	// A fixed-interval /command is fine.
	_, err := m.start(Command{Action: ActionStart, Mode: Fixed, Prompt: "/deploy", Interval: time.Minute})
	require.NoError(t, err)
	require.Len(t, m.loops, 1)
	assert.Equal(t, "/deploy", m.loops[0].Prompt)
}

func TestFixedIntervalReschedules(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	fireAndFinish(t, m, h, 1, "done", false)
	l := m.loops[0]
	require.Len(t, m.loops, 1)
	assert.Equal(t, 1, l.Iteration)
	assert.Equal(t, baseTime.Add(5*time.Minute), l.NextRunAt)
}

func TestBusyDefersWithoutDropping(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	h.busy = true
	m.HandleTick(m.seq)
	assert.Empty(t, h.submitted, "a busy session must not fire")

	h.busy = false
	m.HandleTick(m.seq)
	require.Len(t, h.submitted, 1)
	assert.True(t, m.loops[0].NextRunAt.IsZero())
}

func TestPendingLaunchDefersTheNextFire(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	m.HandleTick(m.seq) // fires; run in flight, NextRunAt zero
	h.now = baseTime.Add(time.Hour)
	m.HandleTick(m.seq) // due again only after the run finishes, not before
	assert.Len(t, h.submitted, 1, "a mid-run tick must not double-fire")
}

func TestStaleTickIgnored(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)
	stale := m.seq

	m.stopAll()
	m.HandleTick(stale)
	assert.Empty(t, h.submitted, "a tick from before the set changed must not fire")
}

func TestRunBindingTellsLoopRunsFromUserRuns(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	m.HandleTick(m.seq)
	m.RunStarted(7)

	// A user-launched run binds nothing and finishes untracked.
	m.RunStarted(8)
	m.RunFinished(8, "user turn", false, false)
	require.Len(t, m.loops, 1)
	assert.Equal(t, 0, m.loops[0].Iteration)
	assert.Empty(t, h.toasts, "a user run must not touch loop state or toast")

	m.RunFinished(7, "done", false, false)
	assert.Equal(t, 1, m.loops[0].Iteration)
}

func TestCancelledRunStopsTheLoop(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	m.HandleTick(m.seq)
	m.RunStarted(7)
	m.RunFinished(7, "partial", false, true)

	assert.Empty(t, m.loops)
	assert.Contains(t, h.lastToast(), "Loop L1 stopped — its run was cancelled.")
}

func TestFailureStreakStopsTheLoop(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	gen := 1
	for range maxFailures {
		fireAndFinish(t, m, h, gen, "", true)
		gen++
		if len(m.loops) == 0 {
			break
		}
		h.now = m.loops[0].NextRunAt // advance to the next wake
	}
	assert.Empty(t, m.loops)
	assert.Contains(t, h.lastToast(), "3 consecutive failed iterations")
}

func TestDoomStopsTheLoop(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	gen := 1
	for range doomThreshold + 1 { // the first identical result seeds the streak
		fireAndFinish(t, m, h, gen, "nothing to do", false)
		gen++
		if len(m.loops) == 0 {
			break
		}
		h.now = m.loops[0].NextRunAt
	}
	assert.Empty(t, m.loops)
	assert.Contains(t, h.lastToast(), "5 identical results in a row")
}

func TestIterationCapStopsTheLoop(t *testing.T) {
	m, h := newTestManager(baseTime)
	// A tiny interval keeps the 24h age rail out of the cap's way; start()
	// bypasses parse, so the clamp does not raise it.
	_, err := m.start(Command{Action: ActionStart, Mode: Fixed, Prompt: "cap", Interval: time.Millisecond})
	require.NoError(t, err)

	gen := 1
	for i := range maxIterations {
		// Vary the answers so the doom guard stays out of the cap's way.
		fireAndFinish(t, m, h, gen, fmt.Sprintf("ok %d", i), false)
		gen++
		if len(m.loops) == 0 {
			break
		}
		h.now = m.loops[0].NextRunAt
	}
	assert.Empty(t, m.loops, "the loop stops at its cap")
	assert.Contains(t, h.lastToast(), "500-iteration cap")
}

func TestAgeExpiresTheLoop(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)

	h.now = baseTime.Add(maxAge + time.Minute)
	fireAndFinish(t, m, h, 1, "ok", false)

	assert.Empty(t, m.loops)
	assert.Contains(t, h.lastToast(), "expired after 1d")
}

func TestSelfPacedLifecycle(t *testing.T) {
	m, h := newTestManager(baseTime)
	m.Handle(ParseArgs("keep the docs tidy"))
	require.Len(t, m.loops, 1)

	// First fire carries the playbook, not the bare goal.
	m.HandleTick(m.seq)
	require.Len(t, h.submitted, 1)
	assert.Contains(t, h.submitted[0], "LOOP: DONE")
	assert.Contains(t, h.submitted[0], "keep the docs tidy")

	// Model-chosen wake wins.
	m.RunStarted(1)
	m.RunFinished(1, "halfway\nLOOP: CONTINUE 10m", false, false)
	assert.Equal(t, baseTime.Add(10*time.Minute), m.loops[0].NextRunAt)

	// No control line falls back to the adaptive cadence.
	h.now = m.loops[0].NextRunAt
	fireAndFinish(t, m, h, 2, "kept going", false)
	assert.Equal(t, baseTime.Add(15*time.Minute), m.loops[0].NextRunAt,
		"iteration 2 lands in the 5m adaptive band")

	// DONE stops the loop.
	h.now = m.loops[0].NextRunAt
	fireAndFinish(t, m, h, 3, "all clean\nLOOP: DONE", false)
	assert.Empty(t, m.loops)
	assert.Contains(t, h.lastToast(), "reported done")
}

func TestStopSemantics(t *testing.T) {
	m, h := newTestManager(baseTime)

	m.Handle(ParseArgs("stop"))
	assert.Contains(t, h.lastToast(), "No active loops.")

	startFixed(t, m) // L1
	m.Handle(ParseArgs("stop"))
	assert.Empty(t, m.loops, "bare stop takes the only loop")
	assert.Contains(t, h.lastToast(), "Loop L1 stopped.")

	startFixed(t, m)                                                                                 // L2
	_, _ = m.start(Command{Action: ActionStart, Mode: Fixed, Prompt: "second", Interval: time.Hour}) // L3
	m.Handle(ParseArgs("stop"))
	assert.Len(t, m.loops, 2, "bare stop with several loops stops nothing")
	assert.Contains(t, h.lastToast(), "Multiple loops active")

	m.Handle(ParseArgs("stop L9"))
	assert.Len(t, m.loops, 2)
	assert.Contains(t, h.lastWarn(), "No loop L9")

	m.Handle(ParseArgs("stop L2"))
	require.Len(t, m.loops, 1)
	assert.Equal(t, "L3", m.loops[0].ID)

	m.Handle(ParseArgs("stop all"))
	assert.Empty(t, m.loops)
	assert.Contains(t, h.lastToast(), "Stopped all 1 loop(s).")

	m.Handle(ParseArgs("stop all"))
	assert.Contains(t, h.lastToast(), "No active loops.")
}

func TestUsageShowsListWhenLoopsRun(t *testing.T) {
	m, h := newTestManager(baseTime)

	m.Handle(ParseArgs(""))
	assert.Contains(t, h.lastToast(), "Repeat a prompt")

	startFixed(t, m)
	m.HandleTick(m.seq) // mark running so the list shows the running state
	m.Handle(ParseArgs(""))
	assert.Contains(t, h.lastToast(), "Active loops:")
	assert.Contains(t, h.lastToast(), "running")
}

func TestSessionSwitchClearsLoops(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m)
	_, _ = m.start(Command{Action: ActionStart, Mode: SelfPaced, Prompt: "second"})

	stale := m.seq
	m.StopForSessionSwitch()

	assert.Empty(t, m.loops)
	assert.Nil(t, m.pending)
	assert.Contains(t, h.lastToast(), "Stopped 2 loop(s) tied to the previous session.")

	m.HandleTick(stale)
	assert.Empty(t, h.submitted, "a tick from the dropped session must not fire")
}

func TestRemainingLoopKeepsFiringAfterOneStops(t *testing.T) {
	m, h := newTestManager(baseTime)
	startFixed(t, m) // L1: fires first (nextRunAt = now)
	_, _ = m.start(Command{Action: ActionStart, Mode: Fixed, Prompt: "second", Interval: time.Hour})
	m.loops[1].NextRunAt = baseTime.Add(time.Hour) // deterministic ordering

	// Stopping L1 (the only runnable one) must leave L2 armed, not unscheduled.
	m.Handle(ParseArgs("stop L1"))
	require.Len(t, m.loops, 1)
	assert.Equal(t, "L2", m.loops[0].ID)

	h.now = baseTime.Add(time.Hour)
	m.HandleTick(m.seq)
	require.Len(t, h.submitted, 1)
	assert.Equal(t, "second", h.submitted[0])
}

func TestTimerActuallyWakes(t *testing.T) {
	m, h := newTestManager(baseTime)
	// start() bypasses parse, so the clamp does not raise a tiny test interval.
	_, err := m.start(Command{Action: ActionStart, Mode: Fixed, Prompt: "fast", Interval: 2 * time.Millisecond})
	require.NoError(t, err)

	// The AfterFunc chain must deliver a wake with a still-valid seq.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		n, last := len(h.wakeSeqs), h.lastWake
		h.mu.Unlock()
		if n > 0 {
			require.Equal(t, m.seq, last)
			m.HandleTick(last)
			require.Len(t, h.submitted, 1)
			assert.Equal(t, "fast", h.submitted[0])
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("timer never delivered a wake")
}
