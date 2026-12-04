package overlays

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/tui/controller"

	"github.com/pulseaiclub/xui"

	ext "github.com/pulseaiclub/phi/ext/go"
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

	o.beginExtConfirm(controller.OverlayMsg{Kind: controller.OverlayExtConfirm})
	o.beginExtSelect(controller.OverlayMsg{Kind: controller.OverlayExtSelect})
	o.beginExtInput(controller.OverlayMsg{Kind: controller.OverlayExtInput})
	o.beginErrorAsk(controller.OverlayMsg{Kind: controller.OverlayErrorAsk, ErrorText: "boom"})

	require.Equal(t, 4, hooks.closed, "confirm, select, input and error each close the panes")
}

func TestConfirmRestoresPreviousActivity(t *testing.T) {
	for _, previous := range []controller.Activity{controller.ActivityIdle, controller.ActivityTools} {
		activity := controller.NewActivityHandler()
		activity.Apply(previous)
		o := testOverlays(activity)
		reply := make(chan controller.ExtConfirmReply, 1)
		request := controller.OverlayMsg{Kind: controller.OverlayExtConfirm, ConfirmReply: reply}
		o.beginExtConfirm(request)
		require.Equal(t, controller.ActivityAwaitingApproval, activity.Current)
		o.resolveExtConfirm(controller.ExtConfirmReply{OK: true})
		require.Equal(t, previous, activity.Current)
		require.True(t, (<-reply).OK)
		o.beginExtConfirm(request)
		o.dismissExtConfirm()
		require.Equal(t, previous, activity.Current)
		require.Empty(t, reply, "timeout dismissal must not send a reply")
	}
}

func TestSelectOverlayReturnsChoiceAndDefault(t *testing.T) {
	activity := controller.NewActivityHandler()
	o := testOverlays(activity)
	reply := make(chan ext.SelectReply, 1)
	o.Apply(controller.OverlayMsg{
		Kind:        controller.OverlayExtSelect,
		Title:       "Model",
		Options:     []string{"small", "large"},
		Default:     1,
		SelectReply: reply,
	})
	require.True(t, o.Active())
	require.Equal(t, controller.ActivityAwaitingApproval, activity.Current)
	ctx := &components.EventContext{}
	require.True(t, o.HandleKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyEnter}))
	require.True(t, ctx.Consume)
	require.Equal(t, ext.SelectReply{Index: 1, Value: "large", OK: true}, <-reply)
	require.False(t, o.Active())
}

func TestSelectOverlayDownMovesOneRow(t *testing.T) {
	o := testOverlays(controller.NewActivityHandler())
	reply := make(chan ext.SelectReply, 1)
	o.Apply(controller.OverlayMsg{
		Kind: controller.OverlayExtSelect, Options: []string{"Red", "Green", "Blue"}, SelectReply: reply,
	})
	for _, key := range []xui.KeyEvent{
		{Code: xui.KeyDown, Press: true},
		{Code: xui.KeyDown, Press: false},
		{Code: xui.KeyEnter, Press: true},
	} {
		o.HandleKey(&components.EventContext{}, key)
	}
	require.Len(t, reply, 1)
	require.Equal(t, ext.SelectReply{Index: 1, Value: "Green", OK: true}, <-reply)
}

func TestInputOverlayReturnsTextAndEscapeCancels(t *testing.T) {
	for _, code := range []xui.KeyCode{xui.KeyEnter, xui.KeyEscape} {
		activity := controller.NewActivityHandler()
		o := testOverlays(activity)
		reply := make(chan ext.InputReply, 1)
		o.Apply(controller.OverlayMsg{
			Kind: controller.OverlayExtInput, Title: "Token", Value: "abc", InputReply: reply,
		})
		if code == xui.KeyEnter {
			o.HandleKey(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyEnd})
			o.HandleKey(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: 'd'})
		}
		o.HandleKey(&components.EventContext{}, xui.KeyEvent{Press: true, Code: code})
		got := <-reply
		if code == xui.KeyEnter {
			require.Equal(t, ext.InputReply{Value: "abcd", OK: true}, got)
		} else {
			require.Equal(t, ext.InputReply{}, got)
		}
		require.False(t, o.Active())
		require.Equal(t, controller.ActivityIdle, activity.Current)
	}
}

func TestReplacingExtensionDialogCancelsPreviousReply(t *testing.T) {
	o := testOverlays(controller.NewActivityHandler())
	previous := make(chan ext.SelectReply, 1)
	o.beginExtSelect(controller.OverlayMsg{Options: []string{"one"}, SelectReply: previous})
	next := make(chan ext.InputReply, 1)
	o.beginExtInput(controller.OverlayMsg{InputReply: next})
	require.Equal(t, ext.SelectReply{}, <-previous)
	require.True(t, o.Active())
	o.Cancel()
	require.Equal(t, ext.InputReply{}, <-next)
}

func TestConfirmPreservesUpdatedActivity(t *testing.T) {
	for _, action := range []string{"reply", "dismiss"} {
		t.Run(action, func(t *testing.T) {
			activity := controller.NewActivityHandler()
			o := testOverlays(activity)
			o.beginExtConfirm(controller.OverlayMsg{Kind: controller.OverlayExtConfirm})
			activity.Apply(controller.ActivityCancelled)
			if action == "reply" {
				o.resolveExtConfirm(controller.ExtConfirmReply{OK: true})
			} else {
				o.dismissExtConfirm()
			}
			require.Equal(t, controller.ActivityCancelled, activity.Current)
		})
	}
}
