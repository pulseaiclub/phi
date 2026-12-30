package commands

import (
	"time"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// Context provides TUI services to command handlers.
// Commands receive this through Run/Build; domain-specific deps arrive
// via closures captured at registration time.
//
// A nested palette page is not part of this surface: only the composer holds
// a live palette, so it hands its own PushPalette to the domain that nests
// (palette refreshes) instead of every handler routing a callback back out.
type Context interface {
	Bus() *controller.Bus
	Toast(msg string, kind toast.ToastKind, d time.Duration)
}

type commandContext struct {
	bus *controller.Bus
}

func (c *commandContext) Bus() *controller.Bus { return c.bus }

func (c *commandContext) Toast(msg string, kind toast.ToastKind, d time.Duration) {
	if c.bus != nil {
		c.bus.Publish(controller.ToastMsg{Message: msg, Kind: kind, Duration: d})
	}
}

// NewContext creates a Context from a bus.
func NewContext(bus *controller.Bus) Context {
	return &commandContext{bus: bus}
}
