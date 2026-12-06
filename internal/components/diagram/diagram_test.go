package diagram

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
)

const flow = "flowchart TD\n  A[Agent] --> B[Executor] --> C{Done?}\n  C -.->|no| A\n"

func widths(lines []components.RichLine) []int {
	out := make([]int, len(lines))
	for i, line := range lines {
		var b strings.Builder
		for _, sp := range line {
			b.WriteString(sp.Text)
		}
		out[i] = xui.StringWidth(b.String(), xui.WidthUnicode)
	}
	return out
}

func TestPaintStyledWhenItFits(t *testing.T) {
	lines, ok, _ := Paint(flow, 60, components.DefaultTheme(), xui.WidthUnicode)
	require.True(t, ok)
	require.NotEmpty(t, lines)

	var text strings.Builder
	foreground := components.DefaultTheme().Foreground.Fg
	for _, line := range lines {
		for _, sp := range line {
			text.WriteString(sp.Text)
		}
	}
	out := text.String()
	// The drawing is art, not source: boxes and arrows, no Mermaid syntax.
	assert.Contains(t, out, "Agent")
	assert.Contains(t, out, "Executor")
	assert.Contains(t, out, "┌", "box-drawing glyphs present")
	assert.Contains(t, out, "▼", "arrowheads present")
	assert.NotContains(t, out, "-->")
	// Styled chunks map onto distinct theme roles: node borders are bold,
	// edges are muted, arrowheads carry the identity color.
	assert.True(t, hasBold(lines) && hasPlain(lines), "node and edge styles differ")
	assert.True(t, hasColor(lines, components.DefaultTheme().Identity.Fg), "arrows use the identity color")
	assert.False(t, onlyColor(lines, foreground), "not a single-color drawing")
}

func hasColor(lines []components.RichLine, fg xui.Color) bool {
	for _, line := range lines {
		for _, sp := range line {
			if sp.Style.Fg.Equal(fg) && strings.TrimSpace(sp.Text) != "" {
				return true
			}
		}
	}
	return false
}

func onlyColor(lines []components.RichLine, fg xui.Color) bool {
	for _, line := range lines {
		for _, sp := range line {
			if !sp.Style.Fg.Equal(fg) && strings.TrimSpace(sp.Text) != "" {
				return false
			}
		}
	}
	return true
}

func hasBold(lines []components.RichLine) bool {
	for _, line := range lines {
		for _, sp := range line {
			if sp.Style.Bold {
				return true
			}
		}
	}
	return false
}

func hasPlain(lines []components.RichLine) bool {
	for _, line := range lines {
		for _, sp := range line {
			if !sp.Style.Bold && strings.TrimSpace(sp.Text) != "" {
				return true
			}
		}
	}
	return false
}

func TestPaintFallsBackToFitWhenWide(t *testing.T) {
	var src strings.Builder
	src.WriteString("flowchart LR\n")
	for i := range 12 {
		fmt.Fprintf(&src, "  n%d[Node%d] --> n%d[Node%d]\n", i, i, i+1, i+1)
	}
	lines, ok, _ := Paint(src.String(), 40, components.DefaultTheme(), xui.WidthUnicode)
	require.True(t, ok)
	require.NotEmpty(t, lines)
	for i, w := range widths(lines) {
		assert.LessOrEqual(t, w, 40, "line %d fits the width", i)
	}
	// A plain fitted drawing is one style per line.
	for _, line := range lines {
		assert.LessOrEqual(t, len(line), 1)
	}
}

func TestPaintRejectsUndrawableSource(t *testing.T) {
	for _, src := range []string{"", "just some prose\n", "sankey-beta\n  A --> B"} {
		_, ok, _ := Paint(src, 60, components.DefaultTheme(), xui.WidthUnicode)
		assert.False(t, ok, "%q should not draw", src)
	}
}

func TestPaintTrimsTrailingPads(t *testing.T) {
	lines, ok, _ := Paint("treeView\n  root\n    a\n    b\n", 80, components.DefaultTheme(), xui.WidthUnicode)
	require.True(t, ok)
	for i, line := range lines {
		var b strings.Builder
		for _, sp := range line {
			b.WriteString(sp.Text)
		}
		assert.True(
			t,
			strings.HasSuffix(b.String(), "root") || strings.HasSuffix(b.String(), "a") ||
				strings.HasSuffix(b.String(), "b"),
			"line %d ends on its label, not a pad: %q",
			i,
			b.String(),
		)
	}
}

func TestKind(t *testing.T) {
	assert.Equal(t, "flowchart", Kind(flow))
	assert.Equal(t, "sequenceDiagram", Kind("\n%% comment\nsequenceDiagram\n  A->>B: hi"))
	assert.Empty(t, Kind("%% only a comment"))
	assert.Empty(t, Kind(""))
}

// A drawing the fit cannot pull into width is cut at the right edge: Paint
// says so; PaintNatural draws it whole.
func TestPaintReportsClippingAndNaturalWidth(t *testing.T) {
	var src strings.Builder
	src.WriteString("flowchart LR\n")
	for i := range 12 {
		fmt.Fprintf(&src, "  n%d[Node%d] --> n%d[Node%d]\n", i, i, i+1, i+1)
	}
	lines, ok, clipped := Paint(src.String(), 40, components.DefaultTheme(), xui.WidthUnicode)
	require.True(t, ok)
	assert.True(t, clipped)
	for i, w := range widths(lines) {
		assert.LessOrEqual(t, w, 40, "line %d fits the width", i)
	}
	assert.NotContains(t, joinLines(lines), "Node12", "the far end is cut")

	natural, ok := PaintNatural(src.String(), components.DefaultTheme())
	require.True(t, ok)
	assert.Greater(t, maxLineWidth(natural, xui.WidthUnicode), 40)
	assert.Contains(t, joinLines(natural), "Node12", "the natural drawing is whole")

	_, ok = PaintNatural("not a diagram", components.DefaultTheme())
	assert.False(t, ok)
}

func joinLines(lines []components.RichLine) string {
	var b strings.Builder
	for _, line := range lines {
		for _, sp := range line {
			b.WriteString(sp.Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestProblemMentionsSupportedTypes(t *testing.T) {
	p := Problem("sankey-beta\n  A --> B")
	assert.Contains(t, p, "sankey")
	assert.Contains(t, p, "flowchart")
	assert.Contains(t, Problem("flowchart TD\n"), "syntax")
}

func TestStylesForEveryKey(t *testing.T) {
	st := ThemeStyles(components.DefaultTheme())
	require.NotEmpty(t, st.Sections)
	keys := []string{
		"node", "label", "edge", "arrow", "edge_label", "subgraph", "subgraph_label",
		"sectionfg:0", "sectionfg:1", "sectionfg:7", "sectionfg:x", "section:0", "class:default", "",
	}
	for _, key := range keys {
		_ = st.For(key)
	}
	assert.Equal(t, st.Sections[0], st.For("sectionfg:0"))
	assert.Equal(t, st.Sections[3], st.For("sectionfg:7"))
	assert.Equal(t, st.EdgeLabel, st.For("sectionfg:x"))
	assert.Equal(t, st.Default, st.For("class:default"))
}
