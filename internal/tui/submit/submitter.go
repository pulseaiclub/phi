package submit

import (
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/components/chat"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tui/commands"
	"github.com/pulseaiclub/phi/internal/tui/composer"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/transcript"
	imgutil "github.com/pulseaiclub/phi/internal/util/image"
)

// OverlayGuard is the overlay surface submit needs: whether session switching
// must wait on a modal, and how to tear open overlays down before a cancel.
type OverlayGuard interface {
	BlocksSessionSwitch() bool
	Cancel()
}

// Submitter owns submit / cancel / slash dispatch and coordinates bash runs.
type Submitter struct {
	ctrl       *controller.EngineController
	commands   *commands.CommandRegistry
	transcript *transcript.TranscriptPane
	activity   *controller.ActivityHandler
	composer   composer.Input
	bash       *BashRunner
	busy       *Busy

	commandContext commands.Context

	bus *controller.Bus

	overlays OverlayGuard
}

// NewSubmitter builds a Submitter from explicit collaborators (no *Editor back-pointer).
// BashRunner is composed internally from transcript/composer/bus. busy is the
// run-state cell the composer also reads; it must be non-nil.
func NewSubmitter(
	ctrl *controller.EngineController,
	commands *commands.CommandRegistry,
	transcript *transcript.TranscriptPane,
	activity *controller.ActivityHandler,
	composer composer.Input,
	bus *controller.Bus,
	commandContext commands.Context,
	overlays OverlayGuard,
	busy *Busy,
) *Submitter {
	if busy == nil {
		panic("submit.NewSubmitter: busy is nil; pass the *Busy shared with the composer")
	}
	return &Submitter{
		ctrl:           ctrl,
		commands:       commands,
		transcript:     transcript,
		activity:       activity,
		composer:       composer,
		bash:           newBashRunner(transcript, composer, bus, ctrl, busy),
		busy:           busy,
		commandContext: commandContext,
		bus:            bus,
		overlays:       overlays,
	}
}

// Submit handles a user prompt from the composer (agent, slash, or bash).
func (s *Submitter) Submit(text string) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "!") {
		if s.bash.HandleSubmit(text) {
			return
		}
	}
	if strings.HasPrefix(text, "/") && s.commands != nil {
		if insert, ok := s.commands.IncompleteSlash(text); ok {
			s.composer.HideCompleters()
			s.composer.SetInput(insert)
			s.composer.SetBashBorderActive(false)
			return
		}
		if s.commandContext != nil && s.commands.DispatchSlash(text, s.commandContext) {
			s.composer.HideCompleters()
			if !s.commands.PreservesDraft(text) {
				s.composer.ClearInput()
				s.composer.ClearPendingImages()
			} else {
				// Strip the invocation line so the next submit sends the prompt
				// instead of re-dispatching the command.
				_, draft, _ := strings.Cut(text, "\n")
				s.composer.SetInput(strings.TrimSpace(draft))
			}
			s.composer.SetBashBorderActive(false)
			return
		}
	}
	s.handleUserInput(text)
}

func buildUserDisplay(text string, refs []chat.Ref, skills []string, images []imgutil.Attachment) string {
	var parts []string
	if len(refs) > 0 {
		labels := make([]string, len(refs))
		for i, r := range refs {
			labels[i] = r.Label()
		}
		parts = append(parts, "Refs: "+strings.Join(labels, " "))
	}
	if len(skills) > 0 {
		parts = append(parts, "Skills: "+strings.Join(skills, ", "))
	}
	if len(images) > 0 {
		labels := make([]string, len(images))
		for i, att := range images {
			labels[i] = att.Label
		}
		parts = append(parts, "Images: "+strings.Join(labels, " "))
	}
	text = strings.TrimSpace(text)
	if text != "" {
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

// promptWithRefs expands attached references into fenced blocks ahead of the
// typed prompt. The model gets the selected lines; the transcript keeps the
// chip labels from buildUserDisplay.
func promptWithRefs(text string, refs []chat.Ref) string {
	if len(refs) == 0 {
		return text
	}
	blocks := make([]string, len(refs))
	for i, r := range refs {
		blocks[i] = r.Block()
	}
	expanded := strings.Join(blocks, "\n\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return expanded
	}
	return expanded + "\n\n" + text
}

func (s *Submitter) handleUserInput(text string) {
	pendingRefs := s.composer.PendingRefs()
	pendingSkills := s.composer.PendingSkills()
	pendingImages := s.composer.PendingImages()
	if (text == "" && len(pendingRefs) == 0 && len(pendingSkills) == 0 && len(pendingImages) == 0) || s.IsBusy() {
		return
	}

	s.composer.HideCompleters()

	llmImages := make([]core.Image, 0, len(pendingImages))
	for _, att := range pendingImages {
		llmImages = append(llmImages, imgutil.ToLLM(att.Result))
	}

	s.activity.Apply(controller.ActivitySubmitting)
	display := buildUserDisplay(text, pendingRefs, pendingSkills, pendingImages)
	s.transcript.ApplySession(session.UserAppend{Text: display, Images: llmImages})
	s.transcript.Sync()
	s.transcript.StickToBottom()

	s.activity.Apply(controller.ActivityWaiting)

	s.composer.ClearInput()
	s.composer.ClearPendingSkills()
	s.composer.ClearPendingImages()
	s.composer.ClearPendingRefs()

	s.ctrl.StartPrompt(promptWithRefs(text, pendingRefs), pendingSkills, llmImages)
}

// cancelledFooterLinger is how long the "cancelled" footer state stays up after
// Cancel before it clears itself, unless a newer activity replaced it.
const cancelledFooterLinger = 1200 * time.Millisecond

// Cancel aborts overlays, bash, or the in-flight agent stream.
func (s *Submitter) Cancel() {
	if s.overlays != nil {
		s.overlays.Cancel()
	}
	if s.bash.Cancel() {
		return
	}
	s.ctrl.Cancel()
	s.transcript.ApplySession(session.CancelStreaming{})
	s.transcript.Sync()
	s.activity.Apply(controller.ActivityCancelled)
	time.AfterFunc(cancelledFooterLinger, func() {
		s.bus.Publish(controller.FooterMsg{Kind: controller.FooterClearIfActivity, If: controller.ActivityCancelled})
	})
}

// RunningBash reports whether a local "!cmd" is in flight.
func (s *Submitter) RunningBash() bool {
	return s.busy.RunningBash()
}

// IsBusy reports agent stream, the pre-token window of a request in flight, or
// local bash activity.
func (s *Submitter) IsBusy() bool {
	return s.busy.IsBusy()
}

// StreamActive reports whether user input should be blocked for stream/overlays.
func (s *Submitter) StreamActive() bool {
	if s.IsBusy() || (s.overlays != nil && s.overlays.BlocksSessionSwitch()) {
		return true
	}
	switch s.activity.Current {
	case controller.ActivitySubmitting,
		controller.ActivityWaiting,
		controller.ActivityStreaming,
		controller.ActivityTools,
		controller.ActivityCompacting,
		controller.ActivityAwaitingApproval,
		controller.ActivityRetrying:
		return true
	default:
		return false
	}
}
