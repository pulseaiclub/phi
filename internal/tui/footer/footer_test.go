package footer

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"

	"github.com/pulseaiclub/phi/internal/components"
)

func TestDrawEmptyFooter(t *testing.T) {
	f := NewFooterChrome(components.DefaultTheme())

	row := components.SurfaceText(f.Draw(components.DrawContext{Method: xui.WidthUnicode}, 40, State{}))
	assert.Empty(t, strings.TrimSpace(row))
}

// The hint is right-aligned; a narrow terminal must not overlap the status.
func TestDrawUpdateHintStaysRightAligned(t *testing.T) {
	f := NewFooterChrome(components.DefaultTheme())
	row := components.SurfaceText(f.Draw(components.DrawContext{Method: xui.WidthUnicode}, 40, State{
		UpdateHint: "v1.2.3 available",
	}))
	assert.True(t, strings.HasSuffix(strings.TrimSpace(row), "v1.2.3 available"), "hint hugs the right edge")
}

// A hint too wide for the footer is dropped, not clipped.
func TestDrawUpdateHintDroppedWhenItCannotFit(t *testing.T) {
	f := NewFooterChrome(components.DefaultTheme())
	row := components.SurfaceText(f.Draw(components.DrawContext{Method: xui.WidthUnicode}, 12, State{
		UpdateHint: "v9.9.9 available",
	}))
	assert.NotContains(t, row, "available")
}
