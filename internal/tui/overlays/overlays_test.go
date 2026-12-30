package overlays

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/tui/controller"

	"github.com/pulseaiclub/xui"
)

func testOverlays(activity *controller.ActivityHandler) *Overlays {
	return NewOverlays(components.DefaultTheme(), activity, nil, nil, nil)
}

// A dialog must reach the user even when a full-screen pane was open: it claims
// the frame and the keyboard from the pane on every entry point.
func TestEveryModalTakesTheFrameFromFullScreenPanes(t *testing.T) {
	replies, texts := []controller.ErrorReply{}, []string{}
	hooks := &recordingHooks{replies: &replies, texts: &texts}
	o := NewOverlays(components.DefaultTheme(), controller.NewActivityHandler(), nil, hooks, nil)

	o.beginErrorAsk(controller.OverlayMsg{Kind: controller.OverlayErrorAsk, ErrorText: "boom"})
	o.beginModelPick()

	require.Equal(t, 1, hooks.closed, "the error dialog closes full-screen panes")
	require.True(t, o.Active())
}

func TestCancelDismissesError(t *testing.T) {
	o := testOverlays(controller.NewActivityHandler())
	o.beginErrorAsk(controller.OverlayMsg{ErrorText: "boom"})
	require.True(t, o.Active())
	o.Cancel()
	require.False(t, o.Active())
}

func TestClearActivityIf(t *testing.T) {
	activity := controller.NewActivityHandler()
	o := testOverlays(activity)
	activity.Apply(controller.ActivityCancelled)
	o.ClearActivityIf(controller.ActivityWaiting)
	require.Equal(t, controller.ActivityCancelled, activity.Current)
	o.ClearActivityIf(controller.ActivityCancelled)
	require.Equal(t, controller.ActivityIdle, activity.Current)
}

func TestPasteUnderModalDoesNotReachComposer(t *testing.T) {
	o := testOverlays(controller.NewActivityHandler())
	ctx := &components.EventContext{}
	require.False(t, o.HandlePaste(ctx, xui.PasteEvent{Text: "draft"}))
	o.beginErrorAsk(controller.OverlayMsg{ErrorText: "boom"})
	require.True(t, o.HandlePaste(ctx, xui.PasteEvent{Text: "ignored"}))
	require.True(t, ctx.Consume)
}
