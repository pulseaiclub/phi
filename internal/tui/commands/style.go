package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/components/listpicker"
	"github.com/pulseaiclub/phi/internal/components/listrows"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

var responseModes = []string{"standard", "brief", "detailed", "critical"}

// responseModeComposer opens the reply picker.
type responseModeComposer interface {
	ShowList(items []listpicker.Item, cfg listpicker.ShowConfig, onAccept, onDelete func(listpicker.Item))
}

// ResponseModeCommands owns the session-only /reply command.
type ResponseModeCommands struct {
	Ctrl     *controller.EngineController
	Bus      *controller.Bus
	composer responseModeComposer
}

// Register wires /reply into the slash-command registry.
func (s *ResponseModeCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "reply",
		Description: "Choose a reply mode — /reply [standard|brief|detailed|critical]",
		Slash:       true,
		Insert:      "/reply",
		Run: func(_ Context, args []string) {
			s.Run(args)
		},
	})
}

// Run opens the picker without arguments, or applies one explicit mode.
func (s *ResponseModeCommands) Run(args []string) {
	if len(args) == 0 {
		s.showPicker()
		return
	}
	if len(args) != 1 {
		publishToast(s.Bus, "Usage: /reply [standard|brief|detailed|critical]", toast.ToastWarning, 4*time.Second)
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

func (s *ResponseModeCommands) showPicker() {
	if s.composer == nil {
		publishToast(s.Bus, "Cannot open reply picker: composer unavailable", toast.ToastError, 4*time.Second)
		return
	}
	active := "standard"
	if s.Ctrl != nil {
		active = s.Ctrl.ResponseStyle()
	}
	s.composer.ShowList(listrows.ReplyItems(active), listrows.ReplyConfig(), s.accept, nil)
}

func (s *ResponseModeCommands) accept(item listpicker.Item) {
	if s.Ctrl == nil {
		publishToast(s.Bus, "Cannot set response mode: controller unavailable", toast.ToastError, 4*time.Second)
		return
	}
	if err := s.Ctrl.SetResponseStyle(item.ID); err != nil {
		publishToast(s.Bus, "Cannot set response mode: "+err.Error(), toast.ToastError, 4*time.Second)
		return
	}
	publishToast(s.Bus, "Reply mode: "+item.ID, toast.ToastSuccess, 2*time.Second)
}

func responseModeAllowed(value string) bool {
	for _, mode := range responseModes {
		if value == mode {
			return true
		}
	}
	return false
}
