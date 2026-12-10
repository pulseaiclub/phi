package commands

import (
	"time"

	"github.com/pulseaiclub/phi/internal/components/listpicker"
	"github.com/pulseaiclub/phi/internal/components/listrows"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/shots"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// shotComposer opens the shots picker and edits the current draft.
type shotComposer interface {
	AppendInput(text string)
	ShowList(items []listpicker.Item, cfg listpicker.ShowConfig, onAccept, onDelete func(listpicker.Item))
}

// ShotsCommands owns the /shot slash command.
type ShotsCommands struct {
	Bus         *controller.Bus
	GlobalPath  string
	ProjectPath string
	composer    shotComposer
}

// Register wires /shot into r as a slash command.
func (s *ShotsCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "shot",
		Description: "Insert a saved prompt — /shot",
		Slash:       true,
		Insert:      "/shot",
		KeepDraft:   true,
		Run: func(_ Context, _ []string) {
			s.Show()
		},
	})
}

// Show reloads both shot files and opens the picker.
func (s *ShotsCommands) Show() {
	list, err := shots.Load(s.GlobalPath, s.ProjectPath)
	if err != nil {
		publishToast(s.Bus, err.Error(), toast.ToastError, 5*time.Second)
		return
	}
	if len(list) == 0 {
		publishToast(s.Bus, "No shots found", toast.ToastWarning, 3*time.Second)
		return
	}
	s.composer.ShowList(listrows.ShotItems(list), listrows.ShotConfig(), func(item listpicker.Item) {
		s.accept(list, item)
	}, nil)
}

// accept inserts the selected prompt without submitting the draft.
func (s *ShotsCommands) accept(list []shots.Shot, item listpicker.Item) {
	for _, shot := range list {
		if shot.Name == item.ID {
			s.composer.AppendInput(shot.Prompt)
			return
		}
	}
}
