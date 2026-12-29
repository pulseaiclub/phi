// Package editor wires the TUI root widget and assembles domain panes.
package editor

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/pulseaiclub/xui"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/app"
	"github.com/pulseaiclub/phi/internal/components/chat"
	"github.com/pulseaiclub/phi/internal/components/listpicker"
	"github.com/pulseaiclub/phi/internal/components/listrows"
	"github.com/pulseaiclub/phi/internal/components/pane"
	"github.com/pulseaiclub/phi/internal/components/specreview"
	"github.com/pulseaiclub/phi/internal/components/status"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/session/shellhist"
	"github.com/pulseaiclub/phi/internal/tui/commands"
	"github.com/pulseaiclub/phi/internal/tui/composer"
	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/tui/footer"
	"github.com/pulseaiclub/phi/internal/tui/overlays"
	"github.com/pulseaiclub/phi/internal/tui/pathutil"
	"github.com/pulseaiclub/phi/internal/tui/submit"
	"github.com/pulseaiclub/phi/internal/tui/transcript"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
	"github.com/pulseaiclub/phi/internal/util/filesearch"
	"github.com/pulseaiclub/phi/internal/util/gitx"
	"github.com/pulseaiclub/phi/internal/util/update"
	"github.com/pulseaiclub/phi/internal/version"
)

// Editor is the TUI root widget: layout composition and the UI-goroutine
// message loop. Cross-component work goes through controller.Bus — producers Publish,
// Draw drains and Update applies. Agent lifecycle lives in controller.EngineController;
// session→widget projection lives in TranscriptPane (Mapper/SubagentStore).
//
// Transport rules: UI→domain is direct calls (NewEditor wires method values,
// never anonymous forwarding closures; signature adapters are named Editor
// methods). Any-goroutine→UI is bus.Publish. See doc/tui.md "Transport rules".
//
// cmd constructs Bus/Controller/App and passes them into NewEditor, which builds
// builtins via commands.NewBuiltinRegistry. Editor does not create
// controller.EngineController or fetch the project singleton.
type Editor struct {
	vx    *xui.XUI
	App   *app.App
	theme components.Theme
	bus   *controller.Bus
	cwd   string

	transcript *transcript.TranscriptPane
	composer   *composer.ComposerPane
	footer     *footer.FooterChrome
	overlays   *overlays.Overlays
	toast      toast.Toast
	diff       *pane.Diff
	code       *pane.Code
	diagram    *pane.Diagram
	diffList   listpicker.State

	pendingSpecReview *controller.SpecReviewMsg

	// The TUI redraws at 60fps; the flowing status highlight moves every fourth
	// frame, matching the ~80ms cadence status.Spinner used to declare.
	spin        *status.Spinner
	spinTick    int
	activity    *controller.ActivityHandler
	extStatus   string
	extProgress map[string]ext.ProgressRequest
	updateHint  string

	ctrl *controller.EngineController

	commands  *commands.CommandRegistry
	extCmds   *commands.ExtCommands
	submitter *submit.Submitter
}

// spinnerFrameDivisor throttles the 60fps app redraw to the status slot's
// ~15Hz spinner cadence.
const spinnerFrameDivisor = 4

// NewEditor builds the TUI panes and wires injected collaborators.
// application, bus, and ctrl must be non-nil.
func NewEditor(
	application *app.App,
	bus *controller.Bus,
	ctrl *controller.EngineController,
	vx *xui.XUI,
	theme components.Theme,
	cwd, modelLabel string,
	skillPaths []string,
	globalShotsPath string,
	projectShotsPath string,
	modelNames []string,
) *Editor {
	e := &Editor{
		vx:       vx,
		App:      application,
		theme:    theme,
		cwd:      cwd,
		bus:      bus,
		ctrl:     ctrl,
		toast:    toast.Toast{Theme: theme},
		footer:   footer.NewFooterChrome(theme),
		spin:     status.NewSpinner(theme.ToolName),
		activity: controller.NewActivityHandler(),
	}
	e.activity.SetOnChange(e.onActivityChange)
	e.transcript = transcript.NewTranscriptPane(theme, e.spin, "Phi "+version.Version)
	e.transcript.SetCopyHandlers(e.bus, e.copyToClipboard)

	// Assembly is a straight line: every pane is built after the things it
	// reads. The composer comes before overlays and the submitter because it
	// needs neither — it reads run state from the shared Busy cell, and the
	// editor routes overlay keys before the composer sees them.
	busy := submit.NewBusy(e.transcript, e.activity)
	registry := commands.NewCommandRegistry()
	cmdCtx := commands.NewContext(e.bus)
	e.composer = composer.NewComposerPane(theme, modelLabel, cwd, composer.Deps{
		Bus:        e.bus,
		Transcript: e.transcript,
		Busy:       busy,
		Commands:   registry,
		CommandCtx: cmdCtx,
		Focus:      e.App,
		Engine:     e.ctrl,
		Redraw:     queueRefresh(vx),
		History:    promptHistory(ctrl),
		Predictor:  composer.NewBashPredictor(cwd),
	})
	e.syncStatusSlot()
	e.overlays = overlays.NewOverlays(theme, e.activity, e.composer, e, modelNames)
	var diffLoaded []func(pane.DiffLoad)
	if vx != nil {
		diffLoaded = append(diffLoaded, func(load pane.DiffLoad) {
			e.bus.Publish(controller.DiffLoadedMsg{
				Generation: load.Generation,
				Request:    load.Request,
				Text:       load.Text,
				ErrorText:  load.ErrorText,
			})
		})
	}
	e.diff = pane.NewDiff(e.theme, cwd,
		e.publishSubmit,
		e.copyToClipboard,
		e.publishToast,
		diffLoaded...,
	)

	e.code = pane.NewCode(e.theme, cwd,
		e.addPendingRef,
		e.publishToast,
	)
	e.diagram = pane.NewDiagram(e.theme, cwd, e.copyToClipboard, e.publishCopyToast)

	e.submitter = submit.NewSubmitter(
		e.ctrl,
		registry,
		e.transcript,
		e.activity,
		e.composer,
		e.bus,
		cmdCtx,
		e.overlays,
		busy,
	)
	// The theme picker marks the built-in the UI started with; a custom palette
	// has no name, so nothing is marked until the first switch.
	themeName, _ := components.ThemeNameOf(theme)
	builtins := commands.NewBuiltinRegistry(
		registry,
		cmdCtx,
		e.bus,
		e.ctrl,
		e.composer,
		e.transcript,
		e.cwd,
		modelNames,
		skillPaths,
		globalShotsPath,
		projectShotsPath,
		themeName,
		e,
		e.submitter,
	)
	e.commands = builtins.Registry
	e.extCmds = builtins.Ext

	// The palette draws inside the transcript area, so the draft below stays
	// clickable; keep it from taking the keyboard. Modal dialogs own it too.
	e.App.ModalInput = func() bool {
		return e.pendingSpecReview != nil || e.composer.PaletteOpen() || e.overlays.Active()
	}

	e.extCmds.Sync()
	return e
}

// Publish sends a message onto the bus from any goroutine / widget callback.
func (e *Editor) Publish(m controller.Msg) {
	e.bus.Publish(m)
}

// Update applies one message on the UI goroutine.
func (e *Editor) Update(m controller.Msg) {
	switch msg := m.(type) {
	case controller.SubmitMsg:
		if e.pendingSpecReview != nil {
			e.toast.Show("Finish the spec review before submitting another task.", toast.ToastWarning, 3*time.Second)
			return
		}
		e.submitter.Submit(msg.Text)
		// NeedsArgs refills the composer without dispatching the slash handler.
		if strings.EqualFold(strings.TrimSpace(msg.Text), "/spec") {
			e.toast.Show("Usage: /spec <task>", toast.ToastWarning, 3*time.Second)
		}
	case controller.ExtPromptMsg:
		if e.pendingSpecReview == nil {
			e.ctrl.StartExtensionPrompt(msg)
		}
	case controller.SpecReviewMsg:
		if e.currentSpecReview(msg) {
			e.pendingSpecReview = &msg
			e.CloseFullScreen()
			e.captureOverlayFocus()
		}
	case controller.CancelStreamMsg:
		e.submitter.Cancel()
	case controller.MentionResultsMsg:
		e.composer.ApplyMentionResults(msg)
	case controller.BashSuggestionsMsg:
		e.composer.ApplyBashSuggestions(msg)
	case controller.DiffLoadedMsg:
		e.diff.ApplyLoaded(pane.DiffLoad{
			Generation: msg.Generation,
			Request:    msg.Request,
			Text:       msg.Text,
			ErrorText:  msg.ErrorText,
		})
	case controller.OverlayMsg:
		e.overlays.Apply(msg)
	case controller.LoopStartedMsg:
		if e.ctrl.CurrentLoop(msg.Gen) {
			e.overlays.ResolveError(controller.ErrorReply{})
			e.activity.Apply(controller.ActivityWaiting)
		}
	case controller.LoopFinishedMsg:
		if !e.ctrl.CurrentLoop(msg.Gen) {
			return
		}
		e.transcript.ApplySession(session.CancelStreaming{})
		e.transcript.Sync()
		e.activity.Apply(controller.ActivityIdle)
		if msg.Cancelled {
			e.activity.Apply(controller.ActivityCancelled)
		}
		if msg.ErrorText != "" {
			e.overlays.Apply(controller.OverlayMsg{Kind: controller.OverlayErrorAsk, ErrorText: msg.ErrorText})
		}
	case controller.FooterMsg:
		e.applyFooterMessage(msg)
	case controller.ToastMsg:
		e.toast.Show(msg.Message, msg.Kind, msg.Duration)
	case controller.CompactionFinishedMsg:
		e.showCompactionResult(msg)
	case controller.ThemeMsg:
		e.applyTheme(msg.Name)
	case controller.ModelChangeMsg:
		switch msg.Kind {
		case "model":
			e.composer.SetModelLabel(msg.Value, string(e.ctrl.ThinkLevel()))
		case "think_level":
			e.composer.SetModelLabel(e.ctrl.ModelName(), msg.Value)
		}
	case controller.ExtSessionEffectsMsg:
		if msg.StatusSet {
			e.extStatus = msg.Status
		}
		if msg.Toast != "" {
			e.toast.Show(msg.Toast, toast.ToastSuccess, 3*time.Second)
		}
	case controller.ExtProgressMsg:
		if e.extProgress == nil {
			e.extProgress = make(map[string]ext.ProgressRequest)
		}
		key := msg.Progress.Key
		if msg.Progress.Done {
			delete(e.extProgress, key)
		} else {
			e.extProgress[key] = msg.Progress
		}
	case controller.BranchLabelMsg:
		e.composer.SetBranchLabel(msg.Text)
		e.vx.QueueRefresh()
	case controller.ExtCommandResultMsg:
		e.extCmds.Apply(msg)
	case controller.ExtTopologyChangedMsg:
		// Extensions changed underneath us (a reload): the agent still holds the old
		// tool schemas and the palette the commands of the process that died.
		if err := e.ctrl.SyncExtensionTools(); err != nil {
			e.toast.Show(err.Error(), toast.ToastError, 4*time.Second)
		}
		e.extCmds.Sync()
	case controller.JobProgressMsg:
		// Applied in drainBus so we can skip Sync when the tree is unchanged.
	}
}

// showCompactionResult maps the domain result to its user-facing notification.
// A committed checkpoint wins over a late cancel: the transcript already shows
// the summary, so reporting cancellation would contradict the session state.
func (e *Editor) showCompactionResult(result controller.CompactionFinishedMsg) {
	const short = 3 * time.Second
	switch {
	case result.Compacted:
		msg := "Compacted context"
		if result.TokensBefore > 0 {
			msg = fmt.Sprintf("Compacted context (was %s tokens)", components.FormatTokens(result.TokensBefore))
		}
		e.toast.Show(msg, toast.ToastSuccess, short)
	case result.Err != nil && !errors.Is(result.Err, context.Canceled):
		e.toast.Show("Compaction failed: "+result.Err.Error(), toast.ToastError, 4*time.Second)
	case errors.Is(result.Err, context.Canceled) || result.Cancelled:
		e.toast.Show("Compaction cancelled", toast.ToastWarning, short)
	default:
		e.toast.Show("Nothing to compact yet", toast.ToastWarning, short)
	}
}

func (e *Editor) drainBus() {
	batch := e.bus.Drain()
	if len(batch) == 0 {
		return
	}
	atBottom := e.transcript.AtBottom()
	agentEvent := false
	for _, m := range batch {
		switch msg := m.(type) {
		case controller.SessionEventMsg:
			if msg.Gen != 0 && !e.ctrl.CurrentLoop(msg.Gen) {
				continue
			}
			agentEvent = true
			e.transcript.ApplySession(msg.Event)
		case controller.JobProgressMsg:
			if e.transcript.ApplyJobProgress(msg.Progress) {
				agentEvent = true
			}
		default:
			e.Update(m)
		}
	}
	if agentEvent {
		e.transcript.Sync()
		e.activity.SyncFromSnap(e.transcript.Snapshot())
		e.syncStatusSlot()
		if atBottom {
			e.transcript.StickToBottom()
		}
	}
}

func (e *Editor) onActivityChange() {
	e.spin.Frame = 0
	e.spinTick = 0
	e.syncStatusSlot()
}

func (e *Editor) advanceSpinner() {
	e.spinTick++
	if e.activity.ShowSpinner() && e.spinTick%spinnerFrameDivisor == 0 {
		e.spin.Tick()
		e.syncStatusSlot()
	}
}

func (e *Editor) syncStatusSlot() {
	e.composer.SetStatus(composer.Status{
		Activity: e.activity.Label(e.transcript.Snapshot()),
		Animate:  e.activity.ShowSpinner(),
		Spinner:  e.spin,
		Usage:    e.transcript.Snapshot().LastUsage(),
		Window:   e.ctrl.ContextWindow(),
	})
}

// ResetActivity drops the footer back to idle after a session switch rewinds
// the transcript (HostUI).
func (e *Editor) ResetActivity() {
	e.activity.Apply(controller.ActivityIdle)
}

// SetExtensionStatus shows an extension-set footer status (HostUI).
func (e *Editor) SetExtensionStatus(status string) {
	e.extStatus = status
}

// StreamActive reports whether input that would collide with the agent or a
// modal must wait (HostUI). It rides the submitter's guard; a nil submitter
// (partial test wiring) means nothing is in flight.
func (e *Editor) StreamActive() bool {
	return e.pendingSpecReview != nil || (e.submitter != nil && e.submitter.StreamActive())
}

func (e *Editor) applyFooterMessage(msg controller.FooterMsg) {
	switch msg.Kind {
	case controller.FooterClearIfActivity:
		e.overlays.ClearActivityIf(msg.If)
	case controller.FooterSetActivity:
		e.activity.Apply(msg.Activity)
	case controller.FooterUpdateAvailable:
		e.updateHint = strings.TrimPrefix(msg.Latest, "v") + " available · phi update"
	}
}

// queueRefresh is the composer's repaint hook; a headless editor (nil vx) has
// no screen to refresh.
func queueRefresh(vx *xui.XUI) func() {
	if vx == nil {
		return nil
	}
	return vx.QueueRefresh
}

// promptHistory returns the prompt recall ring, or nil when recall is off. It
// persists what the user typed under the home directory, so it stays opt-in
// behind PHI_PROMPT_HISTORY.
func promptHistory(ctrl *controller.EngineController) composer.PromptHistory {
	dir := ctrl.SessionDir()
	if dir == "" || !shellhist.PromptsEnabled() {
		return nil
	}
	return shellhist.NewPromptHistory(dir)
}

// OpenDiff and OpenCode each close the other: two full-screen overlays cannot
// both own the frame, and the one underneath would come back on the next Esc.
func (e *Editor) OpenDiff(args []string) {
	e.code.Close()
	if _, err := gitx.Root(context.Background(), e.cwd); err != nil {
		e.diff.Close()
		e.toast.Show("Diff is only available inside a Git repository", toast.ToastError, 4*time.Second)
		e.composer.FocusChat()
		return
	}
	if len(args) == 0 {
		e.diff.Close()
		e.diffList = listpicker.State{}
		e.showChanges(false)
		return
	}
	request, err := diffreview.ParseDiffArgs(args)
	if err != nil {
		e.diff.Close()
		e.toast.Show(err.Error(), toast.ToastWarning, 4*time.Second)
		e.composer.FocusChat()
		return
	}
	if request == nil {
		request = &diffreview.DiffRequest{Mode: diffreview.DiffLocal}
	}
	e.diff.OpenGit(e.cwd, *request)
	e.captureOverlayFocus()
}

// showChanges opens the combined changed-files picker. With restore, it puts
// the previous list state back and warns when the selected change is gone.
func (e *Editor) showChanges(restore bool) {
	root, changes, err := gitx.ChangedFiles(context.Background(), e.cwd)
	if err != nil {
		e.toast.Show(err.Error(), toast.ToastError, 4*time.Second)
		e.composer.FocusChat()
		return
	}
	if len(changes) == 0 {
		e.toast.Show("No changes", toast.ToastSuccess, 2*time.Second)
		e.composer.FocusChat()
		return
	}
	byID := make(map[string]gitx.Change, len(changes))
	for _, change := range changes {
		byID[change.Path] = change
	}
	e.composer.ShowList(listrows.ChangeItems(changes), listrows.ChangeConfig(), func(item listpicker.Item) {
		e.diffList = e.composer.ListState()
		e.diff.OpenChange(root, byID[item.ID])
		e.composer.SetListFocusReturn(e)
		e.captureOverlayFocus()
	}, nil)
	if restore {
		e.composer.RestoreListState(e.diffList)
		if _, exists := byID[e.diffList.SelectedID]; !exists {
			e.toast.Show("Selected change is no longer available; list refreshed", toast.ToastWarning, 3*time.Second)
		}
	}
}

// OpenCode shows a file in the viewer (HostUI). A ":line" suffix puts the
// cursor there. An "@" prefix is expanded to "./" so the shell can complete
// the path. Mermaid sources draw in the diagram pane instead: the user names
// a file, not a viewer, so the extension picks the mode.
func (e *Editor) OpenCode(args []string) {
	path := strings.TrimSpace(strings.Join(args, " "))
	if strings.HasPrefix(path, "@") {
		path = "./" + path[1:]
	}
	if path == "" {
		e.diff.Close()
		e.code.Close()
		e.diagram.Close()
		e.showCodeFiles()
		return
	}
	line := 0
	if base, tail, ok := strings.Cut(path, ":"); ok {
		if n, err := strconv.Atoi(tail); err == nil && n > 0 {
			path, line = base, n
		}
	}
	e.diff.Close()
	if filesearch.IsDiagram(path) {
		// Only one full-screen viewer at a time: the code pane must give
		// way before the drawing takes the frame.
		e.code.Close()
		e.diagram.OpenFile(path)
	} else {
		e.code.OpenAt(path, line)
	}
	e.captureOverlayFocus()
}

// showCodeFiles opens the file picker for every file in the workspace.
func (e *Editor) showCodeFiles() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	paths, truncated, err := filesearch.Search(ctx, e.cwd, "", 10000)
	if err != nil {
		e.toast.Show("List files: "+err.Error(), toast.ToastError, 4*time.Second)
		e.composer.FocusChat()
		return
	}
	cfg := listrows.FileConfig()
	if truncated {
		cfg.Title = "Files (first 10000; use /code path for other files)"
	}
	e.composer.ShowList(listrows.FileItems(paths), cfg, func(item listpicker.Item) {
		// Picker IDs are literal paths, not the @path:line command syntax.
		if filesearch.IsDiagram(item.ID) {
			e.diagram.OpenFile(item.ID)
		} else {
			e.code.OpenAt(item.ID, 0)
		}
		e.composer.SetListFocusReturn(e)
		e.captureOverlayFocus()
	}, nil)
}

func (e *Editor) captureOverlayFocus() {
	e.App.RequestFocus(e)
	e.composer.HideCompleters()
	e.composer.HidePalette()
}

func (e *Editor) currentSpecReview(review controller.SpecReviewMsg) bool {
	return review.Workspace == e.cwd && e.ctrl.CurrentLoop(review.Gen) &&
		review.DraftSessionID != "" && review.DraftSessionID == e.ctrl.SessionID()
}

func (e *Editor) closeSpecReview() {
	e.pendingSpecReview = nil
	if e.overlays.Active() {
		e.FocusEditor()
	} else {
		e.composer.FocusChat()
	}
}

func (e *Editor) handleSpecKey(key xui.KeyEvent) {
	if !key.Press || key.Mods.Has(xui.ModCtrl) || key.Mods.Has(xui.ModAlt) || key.Mods.Has(xui.ModSuper) {
		return
	}
	review := *e.pendingSpecReview
	if !e.currentSpecReview(review) {
		e.closeSpecReview()
		return
	}
	if key.Code != xui.KeyEscape && key.Code != xui.KeyRune {
		return
	}
	action := unicode.ToLower(key.Rune)
	if key.Code == xui.KeyEscape {
		action = 'c'
	}
	switch action {
	case 'a':
		if err := e.ctrl.ApproveSpec(review); err != nil {
			e.toast.Show("Cannot approve spec: "+err.Error(), toast.ToastError, 4*time.Second)
			return
		}
		e.transcript.LoadReplay(e.ctrl.ReplaySnapshot())
		e.transcript.ResetSubagents()
		e.transcript.Sync()
		e.transcript.StickToBottom()
		e.composer.SetModelLabel(e.ctrl.ModelName(), string(e.ctrl.ThinkLevel()))
		e.ResetActivity()
		e.toast.Show("Spec approved — starting implementation.", toast.ToastSuccess, 3*time.Second)
	case 'r':
		if err := e.ctrl.RejectSpec(review, "rejected during review"); err != nil {
			e.toast.Show("Cannot reject spec: "+err.Error(), toast.ToastError, 4*time.Second)
			return
		}
		if err := e.ctrl.RestoreNormalEngine(); err != nil {
			e.toast.Show(
				"Spec rejected, but normal mode could not be restored: "+err.Error()+". Keep this review open and fix the controller before continuing.",
				toast.ToastError,
				6*time.Second,
			)
			return
		}
		e.toast.Show("Spec rejected. The file was kept.", toast.ToastWarning, 3*time.Second)
	case 'e':
		e.toast.Show(
			"Edit "+review.RelativePath+" in your editor, then approve here.",
			toast.ToastSuccess,
			5*time.Second,
		)
		return
	case 'c':
		if err := e.ctrl.RestoreNormalEngine(); err != nil {
			e.toast.Show(
				"Cannot leave spec review: normal mode could not be restored: "+err.Error()+". Fix the controller before continuing.",
				toast.ToastError,
				6*time.Second,
			)
			return
		}
		e.toast.Show("Draft kept at "+review.RelativePath, toast.ToastSuccess, 3*time.Second)
	default:
		return
	}
	e.closeSpecReview()
}

func (e *Editor) Handle(ctx *components.EventContext, ev xui.Event) {
	if e.pendingSpecReview != nil {
		switch event := ev.(type) {
		case xui.KeyEvent:
			e.handleSpecKey(event)
		case xui.MouseEvent:
			e.transcript.HandleMouse(ctx, event, nil)
		}
		ctx.ConsumeAndRedraw()
		return
	}
	if ke, ok := ev.(xui.KeyEvent); ok && ke.CtrlC() {
		e.composer.Handle(ctx, ev)
		return
	}
	if e.diff.Active() {
		e.captureOverlayFocus()
		e.diff.Handle(ctx, ev)
		if !e.diff.Active() {
			if e.diff.ReturnToList() {
				e.showChanges(true)
			} else {
				e.composer.FocusChat()
			}
		}
		return
	}
	if e.code.Active() {
		e.captureOverlayFocus()
		e.code.Handle(ctx, ev)
		if !e.code.Active() {
			e.composer.FocusChat()
		}
		return
	}
	if e.diagram.Active() {
		e.captureOverlayFocus()
		e.diagram.Handle(ctx, ev)
		if !e.diagram.Active() {
			e.composer.FocusChat()
		}
		return
	}
	// Modal overlays replace the composer slot, so they get keys first: the
	// composer never has to ask whether an overlay is blocking it.
	switch ev := ev.(type) {
	case xui.FocusEvent:
		if e.overlays.Active() {
			e.FocusEditor()
			return
		}
	case xui.KeyEvent:
		if e.overlays.HandleKey(ctx, ev) {
			return
		}
	case xui.PasteEvent:
		if e.overlays.HandlePaste(ctx, ev) {
			return
		}
	}
	e.composer.Handle(ctx, ev)
}

// FocusEditor returns keyboard focus to the editor itself; full-screen
// overlays keep keys away from the composer while open (ShellHooks).
func (e *Editor) FocusEditor() { e.App.RequestFocus(e) }

// CloseFullScreen drops a full-screen viewer when a modal dialog arrives: the
// dialog replaces the composer slot, so a pane left open would keep drawing and
// eating keys the dialog needs (ShellHooks).
func (e *Editor) CloseFullScreen() {
	e.diff.Close()
	e.code.Close()
	e.diagram.Close()
}

// publishSubmit feeds diff-review edits through the normal submit path.
func (e *Editor) publishSubmit(text string) {
	e.Publish(controller.SubmitMsg{Text: text})
}

// publishToast is the panes' success-toast callback: it hops to the bus so the
// toast renders on the UI goroutine.
func (e *Editor) publishToast(msg string) {
	e.Publish(controller.ToastMsg{Message: msg, Kind: toast.ToastSuccess, Duration: 2 * time.Second})
}

// publishCopyToast adapts the diagram pane's copy outcome to the shell toast:
// a failed clipboard write must not wear success styling.
func (e *Editor) publishCopyToast(msg string, ok bool) {
	kind := toast.ToastSuccess
	if !ok {
		kind = toast.ToastError
	}
	e.Publish(controller.ToastMsg{Message: msg, Kind: kind, Duration: 2 * time.Second})
}

// copyToClipboard adapts xui's error-returning copy to the panes' bool
// contract.
func (e *Editor) copyToClipboard(text string) bool {
	return e.vx.CopyToClipboard(text) == nil
}

// ModelName reports the active session model to the overlay hooks.
func (e *Editor) ModelName() string {
	return e.ctrl.ModelName()
}

// ResolveErrorReply performs the error dialog's Retry/Copy side effects
// (ShellHooks). It runs on the UI goroutine as the overlay resolves.
func (e *Editor) ResolveErrorReply(r controller.ErrorReply, text string) {
	switch {
	case r.Retry && r.Model != "":
		ok, err := e.ctrl.RetryLastPromptWithModel(r.Model)
		if err != nil {
			e.activity.Apply(controller.ActivityIdle)
			e.toast.Show(err.Error(), toast.ToastError, 4*time.Second)
			return
		}
		e.composer.SetModelLabel(e.ctrl.ModelName(), string(e.ctrl.ThinkLevel()))
		e.syncStatusSlot()
		if !ok {
			e.activity.Apply(controller.ActivityIdle)
			e.toast.Show("Nothing to retry", toast.ToastWarning, 2*time.Second)
			return
		}
		e.activity.Apply(controller.ActivityWaiting)
	case r.Retry:
		e.activity.Apply(controller.ActivityWaiting)
		if !e.ctrl.RetryLastPrompt() {
			e.activity.Apply(controller.ActivityIdle)
			e.toast.Show("Nothing to retry", toast.ToastWarning, 2*time.Second)
		}
	case r.Copy:
		if text == "" {
			return
		}
		if e.copyToClipboard(text) {
			e.toast.Show("Copied to clipboard", toast.ToastSuccess, 2*time.Second)
		} else {
			e.toast.Show("Clipboard unavailable", toast.ToastError, 2*time.Second)
		}
	}
}

// addPendingRef drops a code-viewer reference into the composer and refocuses
// chat; the pane's own toast reports the add.
func (e *Editor) addPendingRef(ref chat.Ref) {
	e.composer.AddPendingRef(ref)
	e.composer.FocusChat()
}

// Draw renders the editor surface for the given draw context.
func (e *Editor) Draw(ctx components.DrawContext) components.Surface {
	e.drainBus()

	e.advanceSpinner()
	_ = e.toast.Visible()

	if review := e.pendingSpecReview; review != nil && !e.currentSpecReview(*review) {
		e.closeSpecReview()
	}
	if e.diff.Active() {
		return e.drawOverlay(ctx, e.diff.Draw(ctx))
	}
	if e.code.Active() {
		return e.drawOverlay(ctx, e.code.Draw(ctx))
	}
	if e.diagram.Active() {
		return e.drawOverlay(ctx, e.diagram.Draw(ctx))
	}

	maxSize := ctx.Max
	root := components.Surface{Size: maxSize, Widget: e}

	footerH := 1
	var chatH int
	var panel specreview.Panel
	if review := e.pendingSpecReview; review != nil {
		panel = specreview.Panel{Title: review.SpecTitle, Path: review.RelativePath}
		chatH = min(panel.PreferredHeight(maxSize.Width, ctx.Method), max(0, maxSize.Height-footerH-3))
	} else if askH, overlay := e.overlays.PreferredBottomHeight(maxSize.Width, ctx.Method); overlay {
		chatH = askH
		maxChatH := maxSize.Height - footerH - 3
		if chatH > maxChatH {
			chatH = maxChatH
		}
		if chatH < 8 {
			chatH = 8
		}
	} else {
		chatH = e.composer.PreferredHeight(maxSize.Width, ctx.Method)
		minChatH := 5
		if len(e.composer.Chat.PendingSkills) > 0 {
			minChatH++
		}
		if chatH < minChatH {
			chatH = minChatH
		}
		maxChatH := maxSize.Height - footerH - 3
		maxChatH = max(maxChatH, minChatH)
		if chatH > maxChatH {
			chatH = maxChatH
		}
	}
	listH := maxSize.Height - chatH - footerH
	if listH < 3 {
		listH = 3
		chatH = maxSize.Height - listH - footerH
		chatH = max(chatH, 5)
	}

	listSurf := e.transcript.Draw(ctx, maxSize.Width, listH)
	listH = e.transcript.ListHeight()

	var chatSurf components.Surface
	if e.pendingSpecReview != nil {
		chatSurf = panel.Draw(e.theme, maxSize.Width, chatH, ctx.Method)
	} else if surf, ok := e.overlays.DrawBottom(ctx, maxSize.Width, chatH); ok {
		chatSurf = surf
	} else {
		chatSurf = e.composer.DrawChat(ctx, maxSize.Width, chatH)
	}
	statusText := e.extStatus
	if len(e.extProgress) > 0 {
		statusText = formatExtProgress(e.extProgress)
	}
	footerSurf := e.footer.Draw(ctx, maxSize.Width, footer.State{
		ExtensionStatus: statusText,
		UpdateHint:      e.updateHint,
	})

	root.Children = []components.SubSurface{
		{Origin: components.Point{X: 0, Y: 0}, Surface: listSurf},
		{Origin: components.Point{X: 0, Y: listH}, Surface: chatSurf, Z: 1},
		{Origin: components.Point{X: 0, Y: maxSize.Height - footerH}, Surface: footerSurf, Z: 2},
	}
	// A picker in the painted tree can take focus on click and receive paste
	// before Editor.Handle, even while a password dialog owns the keyboard.
	if e.pendingSpecReview == nil && !e.overlays.Active() {
		root.Children = append(root.Children, e.composer.PickerOverlays(ctx, listH, maxSize.Width)...)
		// Short terminals need the palette to overlap the draft to fit its rows.
		const minPaletteOverlayHeight = 9
		paletteCtx := ctx.WithConstraints(components.Size{}, components.Size{
			Width:  maxSize.Width,
			Height: max(listH, minPaletteOverlayHeight),
		})
		if pal, ok := e.composer.PaletteOverlay(paletteCtx); ok {
			root.Children = append(root.Children, pal)
		}
		if list, ok := e.composer.ListOverlay(ctx); ok {
			root.Children = append(root.Children, list)
		}
	}
	if e.toast.Visible() {
		toastSurf := e.toast.Draw(ctx)
		root.Children = append(root.Children, components.SubSurface{
			Origin:  components.Point{X: 0, Y: 0},
			Surface: toastSurf,
			Z:       40,
		})
	}
	return root
}

// drawOverlay finishes a full-screen overlay: it keeps keyboard focus on the
// Editor (palette and slash leave it on Chat, where keys would land under the
// overlay) and stacks the toast on top.
func (e *Editor) drawOverlay(ctx components.DrawContext, root components.Surface) components.Surface {
	e.captureOverlayFocus()
	root.Widget = e
	if e.toast.Visible() {
		root.Children = append(root.Children, components.SubSurface{
			Origin:  components.Point{X: 0, Y: 0},
			Surface: e.toast.Draw(ctx),
			Z:       40,
		})
	}
	return root
}

func (e *Editor) requestRedraw() {
	e.App.RequestRedraw()
}

// RequestRedraw asks the app to repaint (safe to bind onto controller.RedrawRelay / controller.Bus).
func (e *Editor) RequestRedraw() {
	e.requestRedraw()
}

// StartUpdateCheck queries GitHub for a newer release in the background and
// surfaces a footer hint when one is available. cacheDir is where the version
// check may store its cache (e.g. project global root); empty disables disk cache.
func (e *Editor) StartUpdateCheck(cacheDir string) {
	ch := update.CheckAsync(update.CheckOptions{
		Current:  version.Version,
		CacheDir: cacheDir,
	})
	go func() {
		info, ok := <-ch
		if !ok || !info.Available {
			return
		}
		e.Publish(controller.FooterMsg{
			Kind:    controller.FooterUpdateAvailable,
			Latest:  info.Latest,
			Current: info.Current,
		})
	}()
}

// StartBranchWatch hot-reloads the git branch in the path label when the
// repo HEAD changes (checkout from another terminal, editor, …).
func (e *Editor) StartBranchWatch() {
	pathutil.WatchBranch(e.cwd, func(label string) {
		e.Publish(controller.BranchLabelMsg{Text: label})
	})
}

func (e *Editor) applyTheme(name string) {
	th, ok := components.ThemeByName(name)
	if !ok {
		return
	}
	e.theme = th
	e.composer.SetTheme(th)
	e.toast.Theme = th
	e.transcript.SetTheme(th)
	e.footer.SetTheme(th)
	e.spin.Style = th.ToolName
	e.syncStatusSlot()
	e.overlays.SetTheme(th)
	e.diff.SetTheme(th)
	e.code.SetTheme(th)
	e.diagram.SetTheme(th)
	e.toast.Show("Theme: "+name, toast.ToastSuccess, 2*time.Second)
	e.vx.QueueRefresh()
}
