package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// /draw hands its arguments to the shell's diagram viewer untouched: path
// splitting is the editor's business, the command only routes.
func TestDrawCommandOpensThroughHost(t *testing.T) {
	bus := controller.NewBus(nil)
	host := &stubHost{}
	r := NewCommandRegistry()
	NewBuiltinRegistry(
		r,
		NewContext(bus),
		bus,
		nil,
		&stubBuiltinComposer{},
		nil,
		"",
		nil,
		[]string{t.TempDir()},
		"",
		host,
		nil,
	)

	assert.Equal(t, "/draw ", r.LookupInsert("draw"))
	require.True(t, r.DispatchSlash("/draw docs/arch.mmd", NewContext(bus)))
	require.Len(t, host.opened, 1)
	assert.Equal(t, []string{"docs/arch.mmd"}, host.opened[0])
	assert.Equal(t, []string{"diagram"}, host.route, "the diagram viewer ran, not code or diff")

	// No path: the editor decides between the picker and an error.
	require.True(t, r.DispatchSlash("/draw", NewContext(bus)))
	assert.Len(t, host.opened, 2)
	assert.Empty(t, host.opened[1])
}
