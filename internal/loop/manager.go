package loop

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Host is the environment a Manager runs in. The TUI's command layer
// implements it; tests use a fake. Everything the loop ever needs from the
// outside goes through these five methods.
type Host interface {
	// Wake delivers a due tick. Called from a time.AfterFunc goroutine; the
	// host wraps it in a message for its own event loop.
	Wake(seq int)
	// Submit runs one loop iteration as if the user had sent it.
	Submit(text string)
	// Busy reports that a turn, bash run, or blocking modal is in flight.
	Busy() bool
	// Toast shows a transient status line for start/stop notices.
	Toast(text string)
	// Warn surfaces refused /loop usage (a bad target or id). Distinct from
	// Toast so the host can render it with a warning style.
	Warn(text string)
	// Now is the injectable clock.
	Now() time.Time
}

// Manager owns a session's active loops and their scheduling. Every method
// except the Wake callback path runs on the host's UI goroutine; the AfterFunc
// goroutine only calls host.Wake, which hands control back through the host's
// event loop before any Manager state is touched.
type Manager struct {
	host Host

	loops   []*Loop
	counter int // id allocation
	// seq invalidates an armed timer after the loop set changed: the timer's
	// captured seq no longer matches, so its tick is dropped. Every mutation
	// that bumps seq must re-arm (armNext) or leave no runnable loops.
	seq   int
	timer *time.Timer

	// pending tags the loop whose iteration was just submitted, before its
	// run reports a generation. runs binds that generation to the loop so the
	// completion path can tell a loop's run from a user-initiated one.
	pending *Loop
	runs    map[int]*Loop
}

// busyRecheck is the retry delay when a due loop finds the session busy. The
// iteration is not dropped; it fires on the first idle recheck.
const busyRecheck = time.Second

func NewManager(host Host) *Manager {
	return &Manager{host: host, runs: make(map[int]*Loop)}
}

// Handle dispatches a parsed /loop invocation.
func (m *Manager) Handle(c Command) {
	switch c.Action {
	case ActionList:
		m.host.Toast(m.listText())
	case ActionUsage:
		if len(m.loops) > 0 {
			m.host.Toast(m.listText())
		} else {
			m.host.Toast(usageText())
		}
	case ActionStop:
		m.stop(c.TargetID)
	case ActionStopAll:
		m.stopAll()
	case ActionStart:
		id, err := m.start(c)
		if err != nil {
			m.host.Warn(err.Error())
			return
		}
		l := m.find(id)
		note := ""
		if c.Note != "" {
			note = " (" + c.Note + ")"
		}
		m.host.Toast(fmt.Sprintf(
			"Loop %s started — %s%s. Runs while this session is idle; stop with /loop stop %s.",
			id, l.cadence(), note, id))
	}
}

// start registers a new loop and arms an immediate wake: the first iteration
// fires on the first idle check.
func (m *Manager) start(c Command) (string, error) {
	prompt := strings.TrimSpace(c.Prompt)
	if prompt == "" {
		return "", errors.New("nothing to loop — give a prompt or a /command")
	}
	// A self-paced /command would silently degrade: its expanded template
	// never carries the LOOP: control line, so the loop would have no way to
	// report done. Require an explicit interval for command loops instead.
	if c.Mode == SelfPaced && strings.HasPrefix(prompt, "/") {
		return "", fmt.Errorf(
			"a /command loop needs an interval — e.g. /loop 5m %s. Self-paced mode (no interval) is for a free-form goal",
			strings.Fields(prompt)[0],
		)
	}
	m.counter++
	id := "L" + strconv.Itoa(m.counter)
	l := &Loop{
		ID:        id,
		Mode:      c.Mode,
		Prompt:    prompt,
		Interval:  c.Interval,
		CreatedAt: m.host.Now(),
		NextRunAt: m.host.Now(),
	}
	m.loops = append(m.loops, l)
	m.arm(l.NextRunAt)
	return id, nil
}

// stop stops one loop by id, or the only active loop when id is empty.
func (m *Manager) stop(id string) {
	if len(m.loops) == 0 {
		m.host.Toast("No active loops.")
		return
	}
	if id == "" {
		if len(m.loops) == 1 {
			m.removeLoop(m.loops[0], "Loop "+m.loops[0].ID+" stopped.")
			return
		}
		m.host.Toast("Multiple loops active — use /loop stop <id> or /loop stop all.\n" + m.listText())
		return
	}
	l := m.find(id)
	if l == nil {
		m.host.Warn("No loop " + id + ". " + m.listText())
		return
	}
	m.removeLoop(l, "Loop "+id+" stopped.")
}

func (m *Manager) stopAll() {
	if len(m.loops) == 0 {
		m.host.Toast("No active loops.")
		return
	}
	n := len(m.loops)
	m.dropAll()
	m.host.Toast(fmt.Sprintf("Stopped all %d loop(s).", n))
}

// StopForSessionSwitch drops every loop because the session that owns them is
// going away. Loops belong to their session; carrying them across /new or
// /resume would fire the old session's prompt into an unrelated conversation.
func (m *Manager) StopForSessionSwitch() {
	if len(m.loops) == 0 {
		return
	}
	n := len(m.loops)
	m.dropAll()
	m.host.Toast(fmt.Sprintf("Stopped %d loop(s) tied to the previous session.", n))
}

// dropAll clears every loop and invalidates the armed timer. Callers toast.
func (m *Manager) dropAll() {
	m.loops = nil
	m.pending = nil
	m.runs = make(map[int]*Loop)
	m.seq++
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
}

// RunStarted binds a just-launched run's generation to the pending loop. Runs
// the user initiated while no loop was firing arrive here with nothing bound
// and are ignored.
func (m *Manager) RunStarted(gen int) {
	if m.pending == nil {
		return
	}
	m.runs[gen] = m.pending
	m.pending = nil
}

// RunFinished advances the loop that owned a finished run. Guard order follows
// Observe: a cancelled run stops the loop outright (an interrupt is a "stop it"
// signal, not a failed iteration), then the self-paced control line, then the
// failure, cap, age, and doom rails.
func (m *Manager) RunFinished(gen int, finalAnswer string, failed, cancelled bool) {
	l, ok := m.runs[gen]
	if !ok {
		return // a user-initiated run, or the loop was stopped mid-flight
	}
	delete(m.runs, gen)

	if cancelled {
		m.removeLoop(l, "Loop "+l.ID+" stopped — its run was cancelled.")
		return
	}
	outcome, wake := l.Observe(m.host.Now(), finalAnswer, failed)
	if outcome == Continue {
		l.NextRunAt = l.nextRun(m.host.Now(), wake)
		m.arm(l.NextRunAt)
		return
	}
	m.removeLoop(l, fmt.Sprintf("Loop %s stopped — %s.", l.ID, l.stopReason(outcome)))
}

// HandleTick checks for a due loop. Called on the UI goroutine after the host
// delivers a Wake as its event-loop message.
func (m *Manager) HandleTick(seq int) {
	if seq != m.seq || len(m.loops) == 0 {
		return
	}
	now := m.host.Now()
	due := m.earliestDue(now)
	if due == nil {
		m.armNext()
		return
	}
	// A run already launching, a busy session, or an open modal defers the
	// fire; the iteration waits for the first idle recheck instead of being
	// dropped.
	if m.pending != nil || m.host.Busy() {
		m.arm(now.Add(busyRecheck))
		return
	}
	m.pending = due
	due.NextRunAt = time.Time{} // mark running
	m.host.Submit(due.firePrompt())
}

// earliestDue returns the loop with the earliest next-run mark that is due.
func (m *Manager) earliestDue(now time.Time) *Loop {
	var due *Loop
	for _, l := range m.loops {
		if l.due(now) && (due == nil || l.NextRunAt.Before(due.NextRunAt)) {
			due = l
		}
	}
	return due
}

// arm schedules a wake for next. Replaces any armed timer; the seq captured in
// the closure decides whether the tick is still valid when it lands.
func (m *Manager) arm(next time.Time) {
	if m.timer != nil {
		m.timer.Stop()
	}
	seq := m.seq
	m.timer = time.AfterFunc(max(next.Sub(m.host.Now()), 0), func() { m.host.Wake(seq) })
}

// armNext arms a wake for the earliest scheduled loop, if any remains. Loops
// mid-run (zero NextRunAt) are skipped; their completion path re-arms.
func (m *Manager) armNext() {
	var next time.Time
	for _, l := range m.loops {
		if l.NextRunAt.IsZero() {
			continue
		}
		if next.IsZero() || l.NextRunAt.Before(next) {
			next = l.NextRunAt
		}
	}
	if !next.IsZero() {
		m.arm(next)
	}
}

// removeLoop drops one loop, invalidates the armed timer, and re-arms for any
// other loops that remain.
func (m *Manager) removeLoop(l *Loop, note string) {
	kept := make([]*Loop, 0, len(m.loops))
	for _, item := range m.loops {
		if item != l {
			kept = append(kept, item)
		}
	}
	m.loops = kept
	if m.pending == l {
		m.pending = nil
	}
	for gen, bound := range m.runs {
		if bound == l {
			delete(m.runs, gen)
		}
	}
	m.seq++
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if note != "" {
		m.host.Toast(note)
	}
	m.armNext()
}

func (m *Manager) find(id string) *Loop {
	for _, l := range m.loops {
		if l.ID == id {
			return l
		}
	}
	return nil
}

// listText renders the active loops for /loop list and stop hints.
func (m *Manager) listText() string {
	if len(m.loops) == 0 {
		return "No active loops."
	}
	var b strings.Builder
	b.WriteString("Active loops:\n")
	now := m.host.Now()
	for _, l := range m.loops {
		when := "running"
		if !l.NextRunAt.IsZero() {
			if d := l.NextRunAt.Sub(now); d > 0 {
				when = "next in " + formatDuration(d.Round(time.Second))
			} else {
				when = "due"
			}
		}
		fmt.Fprintf(&b, "  %s · %s · iter %d · %s · %s\n",
			l.ID, l.cadence(), l.Iteration, when, truncatePrompt(l.Prompt))
	}
	b.WriteString("Stop with /loop stop <id> or /loop stop all.")
	return b.String()
}
