package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

var responseModes = []string{"standard", "brief", "detailed", "critical"}

// ResponseModeCommands owns the session-only /reply command.
type ResponseModeCommands struct {
	Ctrl *controller.EngineController
	Bus  *controller.Bus
}

// Register wires /reply into the slash-command registry.
func (s *ResponseModeCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "reply",
		Description: "Show or set the response mode",
		Slash:       true,
		Insert:      "/reply ",
		Run: func(_ Context, args []string) {
			s.run(args)
		},
	})
}

func (s *ResponseModeCommands) run(args []string) {
	if len(args) == 0 || (len(args) == 1 && strings.EqualFold(args[0], "list")) {
		publishToast(s.Bus, s.listText(), toast.ToastSuccess, 4*time.Second)
		return
	}
	if len(args) != 1 {
		publishToast(s.Bus, "Usage: /reply [list|standard|brief|detailed|critical]", toast.ToastWarning, 4*time.Second)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(args[0]))
	if !responseModeAllowed(mode) {
		publishToast(s.Bus, fmt.Sprintf("Unknown response mode: %s", args[0]), toast.ToastWarning, 4*time.Second)
		return
	}
	if s.Ctrl == nil {
		publishToast(s.Bus, "Cannot set response mode: controller unavailable", toast.ToastError, 4*time.Second)
		return
	}
	if err := s.Ctrl.SetResponseStyle(mode); err != nil {
		publishToast(s.Bus, "Cannot set response mode: "+err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	publishToast(s.Bus, "Reply mode: "+mode, toast.ToastSuccess, 2*time.Second)
}

func (s *ResponseModeCommands) listText() string {
	active := "standard"
	if s.Ctrl != nil {
		active = s.Ctrl.ResponseStyle()
	}
	return fmt.Sprintf("Reply mode\nactive mode: %s\navailable: %s\nuse /reply <value> to update this TUI session", active, strings.Join(responseModes, ", "))
}

func responseModeAllowed(value string) bool {
	for _, mode := range responseModes {
		if value == mode {
			return true
		}
	}
	return false
}
