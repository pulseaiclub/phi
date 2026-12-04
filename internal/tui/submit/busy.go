package submit

import (
	"sync/atomic"

	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/transcript"
)

// Busy is the run-state cell shared by the submitter (writer) and the composer
// (reader). It is built before either of them, so the composer can ask "is
// something in flight?" without holding the Submitter — a dependency that would
// otherwise force the composer to be wired after construction.
type Busy struct {
	transcript *transcript.TranscriptPane
	activity   *controller.ActivityHandler
	bash       atomic.Bool
}

// NewBusy builds the shared run-state cell. transcript and activity may be nil
// in partial wiring; the corresponding source then reports idle.
func NewBusy(transcript *transcript.TranscriptPane, activity *controller.ActivityHandler) *Busy {
	return &Busy{transcript: transcript, activity: activity}
}

// IsBusy reports an agent stream, the pre-token window of a request in flight,
// or local bash activity.
func (b *Busy) IsBusy() bool {
	if b == nil {
		return false
	}
	return b.streaming() || b.bash.Load() || b.turnPending()
}

// RunningBash reports whether a local "!cmd" is in flight.
func (b *Busy) RunningBash() bool {
	return b != nil && b.bash.Load()
}

// SetBash records that a local "!cmd" started or finished.
func (b *Busy) SetBash(running bool) {
	if b != nil {
		b.bash.Store(running)
	}
}

func (b *Busy) streaming() bool {
	return b.transcript != nil && b.transcript.IsStreaming()
}

func (b *Busy) turnPending() bool {
	return b.activity != nil && b.activity.TurnPending()
}
