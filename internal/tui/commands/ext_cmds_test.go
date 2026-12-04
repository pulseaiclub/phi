package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The extensions list page is a palette submenu, and the composer is the only
// holder of a live palette. The nesting target therefore comes from the
// composer the domain was registered with, not from a callback carried on
// commands.Context.
func TestPushSubmenuComesFromComposer(t *testing.T) {
	host := &stubBuiltinComposer{}
	h := &ExtCommands{Composer: host}
	require.NotNil(t, h.pushSubmenu())
}

// Partial wiring: no composer means nowhere to open a page, so the row must
// build with a nil push instead of reaching for a composer that is not there.
func TestPushSubmenuWithoutComposerIsNil(t *testing.T) {
	assert.Nil(t, (&ExtCommands{}).pushSubmenu())
}
