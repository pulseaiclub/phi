package commands

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/tui/controller"
)

func TestResponseModeCommandListsAndValidates(t *testing.T) {
	bus := controller.NewBus(nil)
	mode := &ResponseModeCommands{Bus: bus}
	r := NewCommandRegistry()
	mode.Register(r)
	ctx := NewContext(bus)

	require.Equal(t, "/reply ", r.LookupInsert("reply"))
	require.True(t, r.DispatchSlash("/reply", ctx))
	list := drainToast(t, bus)
	require.Contains(t, list, "available: standard, brief, detailed, critical")

	require.True(t, r.DispatchSlash("/reply detailed", ctx))
	require.Contains(t, drainToast(t, bus), "Cannot set response mode")

	require.True(t, r.DispatchSlash("/reply unknown", ctx))
	require.Equal(t, "Unknown response mode: unknown", drainToast(t, bus))

	require.True(t, r.DispatchSlash("/reply list extra", ctx))
	require.Contains(t, drainToast(t, bus), "Usage: /reply")
}

func TestResponseModeAllowed(t *testing.T) {
	for _, mode := range []string{"standard", "brief", "detailed", "critical"} {
		require.True(t, responseModeAllowed(mode))
	}
	require.False(t, responseModeAllowed("unknown"))
}
