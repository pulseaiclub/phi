package specreview

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
)

func TestPanel(t *testing.T) {
	p := Panel{Title: "Add search\nfilters", Path: ".phi/specs/2026-01-01-search.md"}
	h := p.PreferredHeight(80, xui.WidthUnicode)
	require.Equal(t, 8, h)
	text := components.SurfaceText(p.Draw(components.DefaultTheme(), 80, h, xui.WidthUnicode))
	for _, want := range []string{
		"SPEC DRAFT READY", "title: Add search filters", "saved: " + p.Path,
		"Read-only draft. Approve to start implementation.", "A approve · R reject · E edit file · Esc keep draft",
	} {
		assert.Contains(t, text, want)
	}
}

func TestPanelNarrow(t *testing.T) {
	p := Panel{Title: strings.Repeat("検索", 100), Path: ".phi/specs/2026-01-01-search.md"}
	require.Greater(t, p.PreferredHeight(32, xui.WidthUnicode), 8)
	for width := 1; width <= 55; width++ {
		s := p.Draw(components.DefaultTheme(), width, 7, xui.WidthUnicode)
		text := components.SurfaceText(s)
		for line := range strings.Lines(text) {
			assert.Equal(t, width, xui.StringWidth(strings.TrimSuffix(line, "\n"), xui.WidthUnicode))
		}
		if width >= 18 {
			for _, key := range []string{"A approve", "R reject", "E edit file", "Esc keep draft"} {
				assert.Contains(t, text, key)
			}
		}
	}
}
