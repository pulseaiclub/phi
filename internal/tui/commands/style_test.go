package commands

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/listpicker"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

type responseModeComposerStub struct {
	items  []listpicker.Item
	config listpicker.ShowConfig
	accept func(listpicker.Item)
}

func (s *responseModeComposerStub) ShowList(items []listpicker.Item, cfg listpicker.ShowConfig, onAccept, _ func(listpicker.Item)) {
	s.items = items
	s.config = cfg
	s.accept = onAccept
}

func TestResponseModeCommandOpensPickerWithoutArguments(t *testing.T) {
	composer := &responseModeComposerStub{}
	mode := &ResponseModeCommands{composer: composer}
	r := NewCommandRegistry()
	mode.Register(r)

	require.True(t, r.DispatchSlash("/reply", NewContext(controller.NewBus(nil))))
	require.Equal(t, "Reply modes", composer.config.Title)
	require.Equal(t, "filter reply modes…", composer.config.FilterHint)
	require.NotNil(t, composer.accept)
	require.Equal(t, []string{"standard", "brief", "detailed", "critical"}, responseModeIDs(composer.items))
}

func responseModeIDs(items []listpicker.Item) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestResponseModeCommandListsAndValidates(t *testing.T) {
	bus := controller.NewBus(nil)
	mode := &ResponseModeCommands{Bus: bus}
	r := NewCommandRegistry()
	mode.Register(r)
	ctx := NewContext(bus)

	require.Equal(t, "/reply", r.LookupInsert("reply"))
	require.True(t, r.DispatchSlash("/reply detailed", ctx))
	require.Contains(t, drainToast(t, bus), "Cannot set response mode")

	require.True(t, r.DispatchSlash("/reply unknown", ctx))
	require.Equal(t, "Unknown response mode: unknown", drainToast(t, bus))

	require.True(t, r.DispatchSlash("/reply detailed extra", ctx))
	require.Contains(t, drainToast(t, bus), "Usage: /reply")
}

func TestResponseModeAllowed(t *testing.T) {
	for _, mode := range []string{"standard", "brief", "detailed", "critical"} {
		require.True(t, responseModeAllowed(mode))
	}
	require.False(t, responseModeAllowed("unknown"))
}
