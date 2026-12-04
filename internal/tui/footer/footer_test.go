package footer

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"

	"github.com/pulseaiclub/phi/internal/components"
)

func TestDrawExtensionStatus(t *testing.T) {
	f := NewFooterChrome(components.DefaultTheme())
	row := components.SurfaceText(f.Draw(components.DrawContext{Method: xui.WidthUnicode}, 40, State{
		ExtensionStatus: " review ",
	}))
	assert.Contains(t, row, "review")
	assert.NotContains(t, row, "job")
	assert.NotContains(t, row, "Stopped")
}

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

// A hint that cannot fit beside the status is dropped, not clipped into it.
func TestDrawUpdateHintDroppedWhenItCannotFit(t *testing.T) {
	f := NewFooterChrome(components.DefaultTheme())
	row := components.SurfaceText(f.Draw(components.DrawContext{Method: xui.WidthUnicode}, 12, State{
		ExtensionStatus: "working",
		UpdateHint:      "v9.9.9 available",
	}))
	assert.NotContains(t, row, "available")
}
