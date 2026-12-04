package overlays

import (
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

const testErrText = "request ended without sending any chunks"

// recordingHooks is the ShellHooks stub: it records resolved error replies
// through the caller's slices, so tests keep reading replies/texts directly.
type recordingHooks struct {
	replies *[]controller.ErrorReply
	texts   *[]string
	current string
	closed  int
}

func (*recordingHooks) FocusEditor() {}

func (h *recordingHooks) CloseFullScreen() { h.closed++ }

func (h *recordingHooks) ModelName() string { return h.current }

func (h *recordingHooks) ResolveErrorReply(r controller.ErrorReply, text string) {
	*h.replies = append(*h.replies, r)
	*h.texts = append(*h.texts, text)
}

// errorOverlays builds overlays whose resolve hook records replies.
func errorOverlays(replies *[]controller.ErrorReply, texts *[]string) *Overlays {
	return errorOverlaysWithModels(replies, texts, nil, "")
}

func errorOverlaysWithModels(
	replies *[]controller.ErrorReply,
	texts *[]string,
	models []string,
	current string,
) *Overlays {
	return NewOverlays(
		components.DefaultTheme(),
		controller.NewActivityHandler(),
		nil,
		&recordingHooks{replies: replies, texts: texts, current: current},
		models,
	)
}

func beginErrorAsk(o *Overlays) {
	o.beginErrorAsk(controller.OverlayMsg{Kind: controller.OverlayErrorAsk, ErrorText: testErrText})
}

func openModelPicker(
	t *testing.T,
	replies *[]controller.ErrorReply,
	texts *[]string,
	models []string,
) (*Overlays, *components.EventContext) {
	t.Helper()
	o := errorOverlaysWithModels(replies, texts, models, "primary")
	ctx := &components.EventContext{}
	beginErrorAsk(o)
	o.HandleKey(ctx, pressRune('m'))
	require.NotNil(t, o.modelPick)
	return o, ctx
}

func pressRune(r rune) xui.KeyEvent {
	return xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: r}
}

func TestErrorAskRendersAndResolves(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o := errorOverlays(&replies, &texts)
	beginErrorAsk(o)
	require.NotNil(t, o.err, "expected error dialog")
	require.True(t, o.Active(), "error dialog must block the composer")

	surf, overlay := o.DrawBottom(components.DrawContext{Max: components.Size{Width: 60, Height: 12}}, 60, 12)
	require.True(t, overlay)
	require.Equal(t, 60, surf.Size.Width)
	require.Equal(t, 12, surf.Size.Height)

	h, overlay := o.PreferredBottomHeight(60, 0)
	require.True(t, overlay)
	require.GreaterOrEqual(t, h, 8)

	o.handleErrorKey(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: 'r'})
	require.Nil(t, o.err, "expected cleared")
	require.Len(t, replies, 1)
	require.True(t, replies[0].Retry)
	require.False(t, replies[0].Copy)
	require.Equal(t, testErrText, texts[0], "resolve callback gets the error text")
}

func TestErrorAskKeysResolve(t *testing.T) {
	tests := []struct {
		name string
		key  xui.KeyEvent
		want controller.ErrorReply
	}{
		{"r retries", pressRune('r'), controller.ErrorReply{Retry: true}},
		{"y copies", pressRune('y'), controller.ErrorReply{Copy: true}},
		{"n dismisses", pressRune('n'), controller.ErrorReply{}},
		{"escape dismisses", xui.KeyEvent{Press: true, Code: xui.KeyEscape}, controller.ErrorReply{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []controller.ErrorReply
			var texts []string
			o := errorOverlays(&replies, &texts)
			beginErrorAsk(o)
			o.handleErrorKey(&components.EventContext{}, tt.key)
			require.Len(t, replies, 1)
			require.Equal(t, tt.want, replies[0])
		})
	}
}

func TestErrorAskEnterResolvesSelected(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o := errorOverlays(&replies, &texts)
	beginErrorAsk(o)
	ctx := &components.EventContext{}

	// Down ×2 → Dismiss; Enter resolves empty.
	o.handleErrorKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyDown})
	o.handleErrorKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyDown})
	o.handleErrorKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyEnter})
	require.Len(t, replies, 1)
	require.Equal(t, controller.ErrorReply{}, replies[0])
	require.Nil(t, o.err)
}

func TestErrorDismissClearsOverlay(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o := errorOverlays(&replies, &texts)
	beginErrorAsk(o)
	o.Apply(controller.OverlayMsg{Kind: controller.OverlayErrorDismiss})
	require.Nil(t, o.err, "overlay should clear without resolving")
	require.Empty(t, replies, "dismiss must not invoke the callback")
}

func TestErrorAskKeepsOriginalMessageForCopy(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o := errorOverlays(&replies, &texts)
	original := "  error with surrounding whitespace  "
	o.beginErrorAsk(controller.OverlayMsg{ErrorText: original})
	o.handleErrorKey(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: 'c'})

	require.Len(t, replies, 1)
	require.True(t, replies[0].Copy)
	require.Equal(t, original, texts[0])
}

func TestErrorAskReplacesOtherModals(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o := errorOverlays(&replies, &texts)
	confirmReply := make(chan controller.ExtConfirmReply, 1)
	o.beginExtConfirm(controller.OverlayMsg{
		Kind:         controller.OverlayExtConfirm,
		Title:        "Confirm",
		ConfirmReply: confirmReply,
	})
	beginErrorAsk(o)
	require.Nil(t, o.confirm, "error dialog replaces ext confirm")
	require.NotNil(t, o.err)
	select {
	case <-confirmReply:
		// ext confirm resolved as dismissed
	default:
		require.Fail(t, "replaced ext confirm should resolve")
	}
}

func TestErrorAskSingleModelKeepsThreeOptions(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o := errorOverlaysWithModels(&replies, &texts, []string{"only"}, "only")
	beginErrorAsk(o)
	require.Len(t, o.err.Options, 3, "no switch row without an alternative model")

	surf, overlay := o.DrawBottom(components.DrawContext{Max: components.Size{Width: 60, Height: 12}}, 60, 12)
	require.True(t, overlay)
	require.NotContains(t, components.SurfaceText(surf), "Switch model")

	ctx := &components.EventContext{}
	o.HandleKey(ctx, pressRune('m'))
	require.Nil(t, o.modelPick, "m must be inert with one model")
	require.Empty(t, replies)
	o.HandleKey(ctx, pressRune('r'))
	require.Equal(t, []controller.ErrorReply{{Retry: true}}, replies)
}

func TestErrorAskHotkeysWithMultipleModels(t *testing.T) {
	tests := []struct {
		name string
		key  xui.KeyEvent
		want controller.ErrorReply
	}{
		{"r retries", pressRune('r'), controller.ErrorReply{Retry: true}},
		{"c copies", pressRune('c'), controller.ErrorReply{Copy: true}},
		{"y copies", pressRune('y'), controller.ErrorReply{Copy: true}},
		{"d dismisses", pressRune('d'), controller.ErrorReply{}},
		{"n dismisses", pressRune('n'), controller.ErrorReply{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []controller.ErrorReply
			var texts []string
			o := errorOverlaysWithModels(&replies, &texts, []string{"primary", "secondary"}, "primary")
			beginErrorAsk(o)
			o.HandleKey(&components.EventContext{}, tt.key)
			require.Equal(t, tt.want, replies[0])
			require.Nil(t, o.modelPick)
		})
	}
}

func TestModelPickerOpensAndEscReturnsToError(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	hooks := &recordingHooks{replies: &replies, texts: &texts, current: "primary"}
	o := NewOverlays(
		components.DefaultTheme(),
		controller.NewActivityHandler(),
		nil,
		hooks,
		[]string{"primary", "secondary"},
	)
	ctx := &components.EventContext{}
	beginErrorAsk(o)
	o.HandleKey(ctx, pressRune('m'))
	require.NotNil(t, o.modelPick)
	require.NotNil(t, o.err, "the error dialog waits behind the picker")
	require.True(t, o.Active())
	require.True(t, o.BlocksSessionSwitch())
	h, overlay := o.PreferredBottomHeight(60, 0)
	require.True(t, overlay)
	require.GreaterOrEqual(t, h, 8)

	drawText := func() string {
		surf, ok := o.DrawBottom(components.DrawContext{Max: components.Size{Width: 60, Height: 12}}, 60, 12)
		require.True(t, ok)
		return components.SurfaceText(surf)
	}
	text := drawText()
	require.Contains(t, text, "Select model")
	require.Contains(t, text, "primary (current)")
	require.Contains(t, text, "secondary")
	require.Contains(t, text, "(1/2)")

	o.HandleKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyEscape})
	require.Nil(t, o.modelPick)
	require.NotNil(t, o.err)
	require.Empty(t, replies, "browsing back must not resolve the error")

	// Reopening after a session model change updates the "(current)" marker.
	hooks.current = "secondary"
	o.HandleKey(ctx, pressRune('m'))
	text = drawText()
	require.Contains(t, text, "secondary (current)")
	require.NotContains(t, text, "primary (current)")
}

func TestModelPickerEnterResolvesSwitchReply(t *testing.T) {
	var replies []controller.ErrorReply
	var texts []string
	o, ctx := openModelPicker(t, &replies, &texts, []string{"primary", "secondary"})
	o.HandleKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyDown})

	surf, overlay := o.DrawBottom(components.DrawContext{Max: components.Size{Width: 60, Height: 12}}, 60, 12)
	require.True(t, overlay)
	require.Contains(t, components.SurfaceText(surf), "(2/2)")

	o.HandleKey(ctx, xui.KeyEvent{Press: true, Code: xui.KeyEnter})
	require.Nil(t, o.modelPick)
	require.Nil(t, o.err)
	require.Equal(t, []controller.ErrorReply{{Retry: true, Model: "secondary"}}, replies)
	require.Equal(t, testErrText, texts[0])
}

func TestModelPickerClearsWithErrorDialog(t *testing.T) {
	tests := []struct {
		name  string
		clear func(*Overlays)
	}{
		{"dismiss", func(o *Overlays) {
			o.Apply(controller.OverlayMsg{Kind: controller.OverlayErrorDismiss})
		}},
		{"cancel", func(o *Overlays) { o.Cancel() }},
		{"loop start", func(o *Overlays) { o.ResolveError(controller.ErrorReply{}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []controller.ErrorReply
			var texts []string
			o, _ := openModelPicker(t, &replies, &texts, []string{"primary", "secondary"})

			tt.clear(o)
			require.Nil(t, o.modelPick)
			require.Nil(t, o.err)
			require.False(t, o.Active())
		})
	}
}
