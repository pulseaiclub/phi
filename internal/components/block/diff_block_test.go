package block

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/diffview"
	"github.com/pulseaiclub/phi/internal/components/status"
)

// editOutput is what the edit tool writes for one file: its path, then a bare
// unified diff. body controls how many changed lines the hunk carries.
func editOutput(body int) string {
	var b strings.Builder
	b.WriteString("internal/tui/editor/editor.go\n")
	b.WriteString("--- a/editor.go\n+++ b/editor.go\n")
	fmt.Fprintf(&b, "@@ -10,%d +10,%d @@ func NewEditor(\n", body+1, body+1)
	b.WriteString(" package editor\n")
	for i := range body {
		fmt.Fprintf(&b, "-\told := %d\n+\tnew := %d\n", i, i)
	}
	return b.String()
}

func drawText(b *DiffBlock, width int) string {
	return components.SurfaceText(
		b.Draw(components.DrawContext{Max: components.Size{Width: width, Height: 40}, Method: xui.WidthUnicode}),
	)
}

// Collapsed, an edit row is one title line: the line totals stay visible so
// the transcript still says how big each edit was, and the body is gone.
func TestDiffBlockCollapsedIsTitleOnly(t *testing.T) {
	b := &DiffBlock{
		Name:   "edit",
		Detail: "internal/tui/editor/editor.go",
		Output: editOutput(20),
		Status: status.ToolDone,
		Theme:  components.DefaultTheme(),
	}
	text := drawText(b, 80)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	require.Len(t, lines, 1, "no body while collapsed")
	assert.Contains(t, lines[0], "edit")
	assert.Contains(t, lines[0], "internal/tui/editor/editor.go")
	assert.Contains(t, lines[0], "+20 -20", "totals belong on the title")
	assert.Contains(t, lines[0], "▶")
	assert.NotContains(t, text, "▎")
}

// Expanded, the whole patch shows as a real diff.
func TestDiffBlockExpandedShowsAll(t *testing.T) {
	b := &DiffBlock{
		Name:     "edit",
		Output:   editOutput(20),
		Status:   status.ToolDone,
		Expanded: true,
		Theme:    components.DefaultTheme(),
	}
	s := b.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 60}, Method: xui.WidthUnicode})
	text := components.SurfaceText(s)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	assert.Len(t, lines, 1+3+40)
	assert.Contains(t, lines[0], "▼")
	assert.Contains(t, lines[1], "M  internal/tui/editor/editor.go")
	assert.Contains(t, lines[1], "+20 -20", "the file header repeats the totals right-aligned")
	assert.Contains(t, lines[2], "@@ -10,21 +10,21 @@ func NewEditor(")
	assert.Equal(t, "     package editor", strings.TrimRight(lines[3], " "), "context keeps the code column, no rail")
	assert.Contains(t, lines[4], "▎ -\told := 0")
	assert.Contains(t, lines[5], "▎ +\tnew := 0")
	assert.Contains(t, lines[len(lines)-1], "new := 19")

	// The added row carries the real diff grammar: rail in the add color on
	// the add wash, a gap, the marker, the wash running to the right edge.
	st := diffview.ThemeStyles(components.DefaultTheme())
	row := s.Buffer[5*s.Size.Width : 6*s.Size.Width]
	assert.Equal(t, "▎", row[2].Char)
	assert.Equal(t, st.Add.Fg, row[2].Style.Fg)
	assert.Equal(t, st.AddWash, row[2].Style.Bg)
	assert.Equal(t, " ", row[3].Char)
	assert.Equal(t, "+", row[4].Char)
	assert.Equal(t, st.AddWash, row[len(row)-1].Style.Bg)
}

// Collapsing after expanding hides the body again — the height a transcript
// row reports must follow the toggle both ways.
func TestDiffBlockCollapsesBackToTitle(t *testing.T) {
	b := &DiffBlock{Name: "edit", Output: editOutput(2), Status: status.ToolDone, Theme: components.DefaultTheme()}
	_ = drawText(b, 60)
	b.Handle(&components.EventContext{}, xui.KeyEvent{Code: xui.KeyEnter, Press: true})
	require.True(t, b.Expanded)
	assert.Len(t, strings.Split(strings.TrimSuffix(drawText(b, 60), "\n"), "\n"), 1+3+2*2)
	b.Handle(&components.EventContext{}, xui.KeyEvent{Code: xui.KeyEnter, Press: true})
	assert.False(t, b.Expanded)
	assert.Len(t, strings.Split(strings.TrimSuffix(drawText(b, 60), "\n"), "\n"), 1)
}

// Enter toggles through the shared collapse policy and reports to OnToggle.
func TestDiffBlockToggle(t *testing.T) {
	b := &DiffBlock{Name: "edit", Output: editOutput(2), Status: status.ToolDone, Theme: components.DefaultTheme()}
	var got []bool
	b.OnToggle = func(expanded bool) { got = append(got, expanded) }
	_ = drawText(b, 60) // the title's height is known once drawn
	ctx := &components.EventContext{}
	b.Handle(ctx, xui.KeyEvent{Code: xui.KeyEnter, Press: true})
	assert.True(t, b.Expanded)
	assert.True(t, ctx.Consume && ctx.Redraw)
	require.Equal(t, []bool{true}, got)
	// The title row is the click target; the body is left for selection.
	assert.True(t, b.ClickAt(0, 0))
	assert.False(t, b.ClickAt(0, 3))
}

// A tool named edit whose output is not a diff keeps the plain tool body:
// no totals, nothing when collapsed, the dim text when expanded.
func TestDiffBlockFallsBackToPlainBody(t *testing.T) {
	b := &DiffBlock{
		Name:   "edit",
		Detail: "x.go",
		Output: "no changes needed",
		Status: status.ToolDone,
		Theme:  components.DefaultTheme(),
	}
	assert.Len(t, strings.Split(strings.TrimSuffix(drawText(b, 60), "\n"), "\n"), 1)
	assert.NotContains(t, drawText(b, 60), "+")

	b.Expanded = true
	text := drawText(b, 60)
	assert.Contains(t, text, "no changes needed")
	assert.NotContains(t, text, "▎")
	assert.NotContains(t, text, "+0")

	// An error result is plain too, even when the output holds a diff: the
	// error leads, and the title carries no totals.
	b.Output = editOutput(1)
	b.Error = "anchor not found"
	text = drawText(b, 60)
	assert.Contains(t, text, "Error: anchor not found")
	assert.NotContains(t, strings.Split(text, "\n")[0], "+1 -1")
	assert.NotContains(t, text, "▎")
}

// Copy yields the patch as written, never the painted rows.
func TestDiffBlockCopyTextIsRawPatch(t *testing.T) {
	raw := editOutput(1)
	b := &DiffBlock{
		Name:   "edit",
		Detail: "internal/tui/editor/editor.go",
		Output: raw,
		Status: status.ToolDone,
		Theme:  components.DefaultTheme(),
	}
	_ = drawText(b, 80)
	assert.Equal(t, "edit internal/tui/editor/editor.go\n"+strings.TrimSpace(raw), b.CopyText())
}

// The parsed cache rebuilds when the output changes (a tool patched in
// place) and when the palette does.
func TestDiffBlockCacheRebuildsOnOutputAndTheme(t *testing.T) {
	b := &DiffBlock{Name: "edit", Output: editOutput(1), Status: status.ToolDone, Theme: components.DefaultTheme()}
	_ = drawText(b, 80)
	require.Len(t, b.cache.rows, 5)
	b.Output = editOutput(2)
	_ = drawText(b, 80)
	require.Len(t, b.cache.rows, 7)

	pink := components.PinkTheme()
	b.Theme = pink
	_ = drawText(b, 80)
	assert.Equal(t, diffview.ThemeStyles(pink), b.cache.styles)
}
