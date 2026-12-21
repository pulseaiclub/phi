package commands

import (
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/loop"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/overlays"
)

// LoopCommands owns the /loop command and adapts the composer stack to
// loop.Host. Loop behavior lives in internal/loop; this file only wires it
// into the shell. Everything runs on the UI goroutine — Wake is the sole
// timer-goroutine exit, and it only publishes to the bus.
type LoopCommands struct {
	registry  *CommandRegistry // set by Register; target validation reads the catalog
	bus       *controller.Bus
	submitter extSubmitter
	overlays  *overlays.Overlays
	mgr       *loop.Manager
}

// NewLoopCommands builds the adapter. Register must follow before /loop is
// dispatchable, like every builtin domain.
func NewLoopCommands(bus *controller.Bus, submitter extSubmitter, overlays *overlays.Overlays) *LoopCommands {
	lc := &LoopCommands{bus: bus, submitter: submitter, overlays: overlays}
	lc.mgr = loop.NewManager(lc) // LoopCommands implements loop.Host
	return lc
}

// Register wires /loop into r and keeps the catalog for target validation.
func (lc *LoopCommands) Register(r *CommandRegistry) {
	lc.registry = r
	r.Register(Command{
		Name:        "loop",
		Description: "Repeat a prompt on an interval (/loop 5m check the CI), or self-paced until it reports done",
		Slash:       true,
		NeedsArgs:   true,
		Run: func(_ Context, args []string) {
			lc.dispatch(strings.Join(args, " "))
		},
	})
}

// dispatch validates the target the registry can see, then hands the parsed
// invocation to the manager.
func (lc *LoopCommands) dispatch(args string) {
	cmd := loop.ParseArgs(args)
	if cmd.Action == loop.ActionStart {
		if msg := lc.validateTarget(cmd.Prompt); msg != "" {
			lc.Warn(msg)
			return
		}
	}
	lc.mgr.Handle(cmd)
}

// validateTarget rejects looping a builtin or a local !shell command at start
// time, so a bad target never becomes a loop that resends it every tick.
// Unknown "/name" input reaches the agent as an ordinary prompt elsewhere, so
// it can loop; an extension /command loops by resubmitting itself.
func (lc *LoopCommands) validateTarget(prompt string) string {
	p := strings.TrimSpace(prompt)
	if strings.HasPrefix(p, "!") {
		return "A loop cannot repeat a local !shell command — loop a prompt instead."
	}
	if !strings.HasPrefix(p, "/") {
		return ""
	}
	fields := strings.Fields(p)
	name := strings.TrimPrefix(fields[0], "/")
	if name == "" {
		return "" // bare "/" is a prompt, like everywhere else
	}
	if cmd, ok := lc.registry.lookup(name); ok && !cmd.fromExt {
		return "/" + cmd.Name + " is a builtin — a loop can only repeat a prompt or an extension /command."
	}
	return ""
}

// StopForSessionSwitch drops every loop because the session that owns them is
// going away.
func (lc *LoopCommands) StopForSessionSwitch() {
	lc.mgr.StopForSessionSwitch()
}

// RunStarted binds a just-launched run's generation to a pending loop fire.
// The editor forwards every LoopStartedMsg; user-initiated runs bind nothing.
func (lc *LoopCommands) RunStarted(gen int) { lc.mgr.RunStarted(gen) }

// RunFinished advances the loop that owned a finished run. failed mirrors
// LoopFinishedMsg.ErrorText being set; cancelled stops the loop outright.
func (lc *LoopCommands) RunFinished(gen int, finalText string, failed, cancelled bool) {
	lc.mgr.RunFinished(gen, finalText, failed, cancelled)
}

// HandleTick processes a scheduler wake the editor drained from the bus.
func (lc *LoopCommands) HandleTick(seq int) { lc.mgr.HandleTick(seq) }

// loop.Host — direct passes into the composer stack; no loop logic here.

func (lc *LoopCommands) Wake(seq int) { lc.bus.Publish(controller.LoopTickMsg{Seq: seq}) }

func (lc *LoopCommands) Submit(text string) { lc.submitter.Submit(text) }

func (lc *LoopCommands) Busy() bool {
	return lc.submitter.IsBusy() || (lc.overlays != nil && lc.overlays.BlocksSessionSwitch())
}

func (lc *LoopCommands) Toast(text string) {
	publishToast(lc.bus, text, toast.ToastSuccess, 3*time.Second)
}

func (lc *LoopCommands) Warn(text string) {
	publishToast(lc.bus, text, toast.ToastWarning, 4*time.Second)
}

func (*LoopCommands) Now() time.Time { return time.Now() }
