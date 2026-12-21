package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pulseaiclub/phi/internal/tui/controller"
)

func TestBranchCommandRegistersSlash(t *testing.T) {
	r := NewCommandRegistry()
	b := NewBranchCommands(controller.NewBus(nil), "", &stubBuiltinComposer{}, &stubHost{})
	b.Register(r)

	assert.Equal(t, "/branch ", r.LookupInsert("branch"))
	assert.True(t, r.DispatchSlash("/branch", NewContext(controller.NewBus(nil))))
}

func TestRunWithTooManyArgumentsToastsUsage(t *testing.T) {
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, "", nil, nil)

	b.Run([]string{"a", "b", "c"})

	assert.Contains(t, drainToast(t, bus), "Usage: /branch [name] [base]")
}
