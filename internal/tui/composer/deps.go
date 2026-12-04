package composer

import (
	"context"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chat"
	"github.com/pulseaiclub/phi/internal/components/layout"
	"github.com/pulseaiclub/phi/internal/components/palette"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	imgutil "github.com/pulseaiclub/phi/internal/util/image"
)

// Input is the composer surface Submitter (and its BashRunner) use.
type Input interface {
	HideCompleters()
	ClearInput()
	SetInput(text string)
	PendingSkills() []string
	PendingImages() []imgutil.Attachment
	PendingRefs() []chat.Ref
	ClearPendingSkills()
	ClearPendingImages()
	ClearPendingRefs()
	SetBashBorderActive(active bool)
}

// BashPredictor ranks full-line completions for text typed in "!" mode. Queries
// and results preserve shell quoting and whitespace; the composer lists them.
// Predict is called off the UI goroutine. It must respect ctx — a new query
// cancels the one before it — and be safe against overlapping calls: the
// composer cancels the previous context but does not wait for it to return.
type BashPredictor interface {
	Predict(ctx context.Context, typed string) ([]controller.BashSuggestion, error)
}

// PromptHistory is the composer's recall store: the last N submitted prompts
// for the current project, oldest first.
type PromptHistory interface {
	Entries() []string
	Append(text string) error
}

// BusyChecker reports work in flight so Esc can cancel it (submit.Busy).
type BusyChecker interface {
	RunningBash() bool
	IsBusy() bool
}

// Focuser moves keyboard focus; nil means the root widget (*app.App).
type Focuser interface {
	RequestFocus(w components.Widget)
}

// Engine is the session surface the composer needs (*controller.EngineController).
type Engine interface {
	ImageEnabled() bool
	Close()
}

// OverlayComposer is the composer surface modal overlays need.
type OverlayComposer interface {
	HideCompleters()
	HidePalette()
}

// LabelComposer receives the composer status slot (activity or token labels).
type LabelComposer interface {
	SetBottomLeftLabel(layout.BorderLabel)
	ClearBottomLeftLabel()
}

// PaletteComposer receives hook and builtin palette updates.
type PaletteComposer interface {
	SetPaletteCommands([]palette.PaletteCommand)
	PushPalette(title string, cmds []palette.PaletteCommand)
}
