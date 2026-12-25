package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

type fakeLoopSubmitter struct {
	submitted []string
	busy      bool
}

func (f *fakeLoopSubmitter) IsBusy() bool       { return f.busy }
func (f *fakeLoopSubmitter) Submit(text string) { f.submitted = append(f.submitted, text) }

func newLoopTest(t *testing.T) (*LoopCommands, *CommandRegistry, *controller.Bus, *fakeLoopSubmitter) {
	t.Helper()
	bus := controller.NewBus(nil)
	r := NewCommandRegistry()
	sub := &fakeLoopSubmitter{}
	lc := NewLoopCommands(bus, sub, nil) // overlays stay nil; Busy covers it
	lc.Register(r)
	// A couple of builtin-shaped commands so target validation sees a catalog.
	r.Register(Command{Name: "new", Slash: true, Run: func(Context, []string) {}})
	r.Register(Command{Name: "compact", Slash: true, Run: func(Context, []string) {}})
	return lc, r, bus, sub
}

// waitTick drains the bus until the scheduler's wake lands, then processes it.
// The wake is published from a time.AfterFunc goroutine, hence the poll.
// Non-tick messages seen along the way are returned for toast assertions.
func waitTick(t *testing.T, lc *LoopCommands, bus *controller.Bus) []controller.Msg {
	t.Helper()
	var seen []controller.Msg
	require.Eventually(t, func() bool {
		for _, m := range bus.Drain() {
			if tick, ok := m.(controller.LoopTickMsg); ok {
				lc.HandleTick(tick.Seq)
				return true
			}
			seen = append(seen, m)
		}
		return false
	}, 2*time.Second, 2*time.Millisecond)
	return seen
}

// toastWith returns the first toast on the bus whose message contains want.
func toastWith(t *testing.T, bus *controller.Bus, want string) (controller.ToastMsg, bool) {
	t.Helper()
	for _, m := range bus.Drain() {
		if tm, ok := m.(controller.ToastMsg); ok && strings.Contains(tm.Message, want) {
			return tm, true
		}
	}
	return controller.ToastMsg{}, false
}

// assertNoActiveLoop asks /loop list and expects the empty answer.
func assertNoActiveLoop(t *testing.T, lc *LoopCommands, bus *controller.Bus) {
	t.Helper()
	lc.dispatch("list")
	tm, ok := toastWith(t, bus, "No active loops.")
	require.True(t, ok, "expected the no-active-loops toast")
	assert.Equal(t, toast.ToastSuccess, tm.Kind)
}

func TestLoopTargetValidation(t *testing.T) {
	lc, r, _, _ := newLoopTest(t)
	require.True(t, r.registerExt(Command{Name: "deploy", Slash: true, Run: func(Context, []string) {}}))

	rejected := map[string]string{
		"/new":      "builtin",
		"/loop":     "builtin",
		"/compact":  "builtin",
		"!rm -rf /": "!shell",
	}
	for target, want := range rejected {
		assert.Contains(t, lc.validateTarget(target), want, "validateTarget(%q)", target)
	}
	for _, target := range []string{"fix the CI", "/unknown-cmd", "/", "/deploy", ""} {
		assert.Empty(t, lc.validateTarget(target), "validateTarget(%q) should pass", target)
	}
}

func TestLoopDispatchStartsAndFires(t *testing.T) {
	lc, _, bus, sub := newLoopTest(t)

	require.True(t, lc.registry.DispatchSlash("/loop 30m fix the CI", NewContext(bus)))
	seen := waitTick(t, lc, bus)
	require.Len(t, sub.submitted, 1)
	assert.Equal(t, "fix the CI", sub.submitted[0])

	// The started notice went through the bus as a success toast.
	for _, m := range seen {
		if tm, ok := m.(controller.ToastMsg); ok {
			assert.Equal(t, toast.ToastSuccess, tm.Kind)
			assert.Contains(t, tm.Message, "Loop L1 started")
			return
		}
	}
	t.Fatalf("start should toast success, got %+v", seen)
}

func TestLoopDispatchBuiltinRejected(t *testing.T) {
	lc, _, bus, sub := newLoopTest(t)

	require.True(t, lc.registry.DispatchSlash("/loop 30m /new", NewContext(bus)))
	tm, ok := toastWith(t, bus, "builtin")
	require.True(t, ok, "a builtin target should warn")
	assert.Equal(t, toast.ToastWarning, tm.Kind)

	assertNoActiveLoop(t, lc, bus)
	assert.Empty(t, sub.submitted, "a rejected target must not become a loop")
}

func TestLoopStopThroughSlash(t *testing.T) {
	lc, _, bus, sub := newLoopTest(t)

	require.True(t, lc.registry.DispatchSlash("/loop 30m fix the CI", NewContext(bus)))
	waitTick(t, lc, bus)
	require.Len(t, sub.submitted, 1)

	require.True(t, lc.registry.DispatchSlash("/loop stop", NewContext(bus)))
	_, ok := toastWith(t, bus, "Loop L1 stopped.")
	require.True(t, ok, "stop should toast")

	// The stale tick after the stop must not fire, and none is armed anymore.
	lc.HandleTick(99999)
	assert.Len(t, sub.submitted, 1)
	assertNoActiveLoop(t, lc, bus)
}
