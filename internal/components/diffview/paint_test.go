package diffview

import (
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/codeview"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

func TestPaintUnifiedDiff(t *testing.T) {
	doc, err := diffreview.Parse(`diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1 +1 @@
-old
+new
`)
	require.NoError(t, err)
	rows := doc.Rows()
	vis := make([]Vis, 0, len(rows))
	for i := range rows {
		vis = append(vis, Vis{Kind: VisRow, Doc: i, Active: i == 0})
	}
	surf := Paint(components.DrawContext{Max: components.Size{Width: 80, Height: 16}, Method: xui.WidthUnicode}, Model{
		Theme:       components.DefaultTheme(),
		Title:       "diff · working tree",
		Rows:        rows,
		Vis:         vis,
		Highlighted: HighlightRows(rows, ThemeStyles(components.DefaultTheme())),
	})
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "working tree")
	assert.Contains(t, text, "main.go")
}

func TestPaintDoesNotMutateCachedHighlightSpans(t *testing.T) {
	doc, err := diffreview.Parse(`diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1 +1 @@
-oldValue
+newValue
`)
	require.NoError(t, err)
	rows := doc.Rows()
	th := components.DefaultTheme()
	highlighted := HighlightRows(rows, ThemeStyles(th))
	require.NotEmpty(t, highlighted)

	var codeDoc int
	for i, row := range rows {
		if row.Kind != diffreview.RowAdd && row.Kind != diffreview.RowDelete {
			continue
		}
		if _, ok := highlighted[i]; ok {
			codeDoc = i
			break
		}
	}
	before := append([]components.Span(nil), highlighted[codeDoc]...)

	vis := []Vis{{Kind: VisRow, Doc: codeDoc, Active: true}}
	ctx := components.DrawContext{Max: components.Size{Width: 80, Height: 8}, Method: xui.WidthUnicode}
	_ = Paint(ctx, Model{Theme: th, Rows: rows, Vis: vis, Highlighted: highlighted})
	vis[0].Active = false
	_ = Paint(ctx, Model{Theme: th, Rows: rows, Vis: vis, Highlighted: highlighted})

	got := highlighted[codeDoc]
	require.Len(t, got, len(before))
	for i := range got {
		assert.Equal(t, before[i].Style.Bg, got[i].Style.Bg, "span %d bg mutated after cursor moved", i)
	}
}

// A caller that passes its own Styles gets exactly those colors: the palette is
// the tuning knobs for this pane, not a derived read-only view of the theme.
func TestPaintUsesCallerStyles(t *testing.T) {
	doc, err := diffreview.Parse(`diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1 +1 @@
-gone
+kept
`)
	require.NoError(t, err)
	rows := doc.Rows()
	styles := ThemeStyles(components.DefaultTheme())
	styles.Delete = xui.Style{Fg: xui.RGBColor(0x11, 0x22, 0x33)}
	styles.Add = xui.Style{Fg: xui.RGBColor(0x44, 0x55, 0x66)}

	// The two changed rows, in document order: the header rows above them carry
	// no change color.
	var changes []int
	for i, row := range rows {
		if row.Kind == diffreview.RowDelete || row.Kind == diffreview.RowAdd {
			changes = append(changes, i)
		}
	}
	require.Len(t, changes, 2)

	vis := make([]Vis, 0, len(rows))
	for i := range rows {
		vis = append(vis, Vis{Kind: VisRow, Doc: i})
	}
	surf := Paint(components.DrawContext{Max: components.Size{Width: 80, Height: 16}, Method: xui.WidthUnicode}, Model{
		Theme:  components.DefaultTheme(),
		Styles: styles,
		Rows:   rows,
		Vis:    vis,
	})

	// Paint draws the viewport from screen row 1, so a document row lands one
	// screen row lower.
	var sawDelete, sawAdd bool
	for _, row := range changes {
		for x := 0; x < surf.Size.Width; x++ {
			cell := surf.Buffer[(row+1)*surf.Size.Width+x]
			switch cell.Style.Fg {
			case styles.Delete.Fg:
				sawDelete = true
			case styles.Add.Fg:
				sawAdd = true
			}
		}
	}
	assert.True(t, sawDelete, "the delete row uses the caller's delete color")
	assert.True(t, sawAdd, "the add row uses the caller's add color")
}

func TestPaintShortcutRibbonMatchesCodeViewer(t *testing.T) {
	th := components.DefaultTheme()
	hints := []codeview.Hint{{Key: "j/k", Action: "MOVE"}, {Key: "q", Action: "QUIT"}}
	ctx := components.DrawContext{Max: components.Size{Width: 100, Height: 8}, Method: xui.WidthUnicode}
	diff := Paint(ctx, Model{Theme: th, Status: "main.go:2:1", Shortcuts: hints})
	code := codeview.Paint(ctx, codeview.Model{
		Theme: th, Styles: codeview.ThemeStyles(th), Status: "main.go:2:1", Help: hints,
	})
	y := diff.Size.Height - 1
	for x := range diff.Size.Width {
		i := y*diff.Size.Width + x
		assert.Equal(t, code.Buffer[i].Style, diff.Buffer[i].Style, "status cell %d", x)
	}
}

func TestPaintShortcutRibbonLeavesPromptAlone(t *testing.T) {
	ctx := components.DrawContext{Max: components.Size{Width: 100, Height: 8}, Method: xui.WidthUnicode}
	hints := []codeview.Hint{{Key: "j/k", Action: "MOVE"}, {Key: "q", Action: "QUIT"}}
	surf := Paint(ctx, Model{Theme: components.DefaultTheme(), Status: "main.go:2:1", Shortcuts: hints})
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "j/k MOVE")
	assert.Contains(t, text, "q QUIT")

	surf = Paint(ctx, Model{
		Theme: components.DefaultTheme(), Shortcuts: hints, PromptKind: "/", Prompt: "needle",
	})
	text = components.SurfaceText(surf)
	assert.Contains(t, text, "/ needle")
	assert.NotContains(t, text, "j/k MOVE", "the search prompt owns the status row")
}

func TestPaintHelpDoesNotUseSelectionBg(t *testing.T) {
	th := components.DefaultTheme()
	surf := Paint(components.DrawContext{Max: components.Size{Width: 80, Height: 16}, Method: xui.WidthUnicode}, Model{
		Theme: th,
		Help:  true,
	})
	require.NotEmpty(t, surf.Children)
	for _, c := range surf.Children[0].Surface.Buffer {
		assert.NotEqual(t, th.SelectionBg.Bg, c.Style.Bg)
	}
}

// sampleDiff is a two-hunk, two-file diff covering every row class the
// painter distinguishes.
const sampleDiff = `diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -4,3 +4,4 @@
 import "fmt"
-oldValue := 1
+newValue := 2
+extra := 3
 }
diff --git a/born.go b/born.go
--- /dev/null
+++ b/born.go
@@ -0,0 +1,1 @@
+package born
`

func sampleRows(t *testing.T) []diffreview.Row {
	t.Helper()
	doc, err := diffreview.Parse(sampleDiff)
	require.NoError(t, err)
	return doc.RowsWithOptions(diffreview.RenderOptions{
		ShowFileHeaders: true,
		ShowHunkHeaders: true,
		ShowContext:     true,
		ShowLineNumbers: true,
	})
}

// paintAll paints rows into a wide surface and returns it with the screen
// row of each document row (the viewport starts on screen row 1).
func paintAll(t *testing.T, rows []diffreview.Row, th components.Theme) (components.Surface, map[int]int) {
	t.Helper()
	st := ThemeStyles(th)
	vis := make([]Vis, 0, len(rows))
	for i := range rows {
		vis = append(vis, Vis{Kind: VisRow, Doc: i})
	}
	surf := Paint(components.DrawContext{Max: components.Size{Width: 80, Height: 40}, Method: xui.WidthUnicode}, Model{
		Theme:       th,
		Styles:      st,
		Rows:        rows,
		Vis:         vis,
		Highlighted: HighlightRows(rows, st),
	})
	screen := make(map[int]int, len(rows))
	for i := range rows {
		screen[i] = i + 1
	}
	return surf, screen
}

func rowKindIndex(rows []diffreview.Row, kind diffreview.RowKind) int {
	for i, row := range rows {
		if row.Kind == kind {
			return i
		}
	}
	return -1
}

// A live query washes its hits inside the painted row: the code text starts
// after the gutter, and the wash lands on the query's own bytes.
func TestPaintRowWashesSearchHits(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	s := components.NewSurface(40, 1, nil)
	PaintRow(&s, 0, 0, 40, RowPaint{
		Row:       diffreview.Row{Kind: diffreview.RowAdd, Code: "one needle two", Gutter: "+"},
		Gutter:    "+",
		Styles:    st,
		Match:     "needle",
		MatchFold: true,
	}, xui.WidthUnicode)

	assert.Equal(t, "n", s.Buffer[5].Char, "the hit starts at code byte 4, after the 1-cell gutter")
	assert.Equal(t, st.Search.Bg, s.Buffer[5].Style.Bg)
	assert.NotEqual(t, st.Search.Bg, s.Buffer[1].Style.Bg, "code bytes outside the query stay plain")

	// A file row's hit inside the path washes too, past the status prefix.
	f := components.NewSurface(40, 1, nil)
	PaintRow(&f, 0, 0, 40, RowPaint{
		Row:       diffreview.Row{Kind: diffreview.RowFile, FileStatus: diffreview.FileModified, Text: "a/b.go"},
		Styles:    st,
		Match:     "b.go",
		MatchFold: true,
	}, xui.WidthUnicode)
	assert.Equal(t, "b", f.Buffer[5].Char, "M  a/ is three bytes of prefix before the path hit")
	assert.Equal(t, st.Search.Bg, f.Buffer[5].Style.Bg, "the path hit washes after the M  prefix")
}

// An added row is one tinted bar: the wash runs under the gutter, the code,
// and the empty cells out to the right edge, so the gutter starts at column
// 0. A context row has neither wash.
func TestPaintRowWashSpansFullRow(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	rows := sampleRows(t)
	surf, screen := paintAll(t, rows, th)

	add := rowKindIndex(rows, diffreview.RowAdd)
	require.GreaterOrEqual(t, add, 0)
	y := screen[add]
	assert.Equal(t, " ", surf.Buffer[y*surf.Size.Width].Char, "gutter starts at column 0")
	assert.Equal(t, "+", surf.Buffer[y*surf.Size.Width+4].Char)
	for x := range surf.Size.Width {
		cell := surf.Buffer[y*surf.Size.Width+x]
		assert.Equal(t, st.AddWash, cell.Style.Bg, "column %d broke the add wash", x)
	}

	ctx := rowKindIndex(rows, diffreview.RowContext)
	y = screen[ctx]
	assert.Equal(t, "4", surf.Buffer[y*surf.Size.Width].Char, "context gutter also starts at column 0")
	assert.Equal(t, xui.Color{}, surf.Buffer[y*surf.Size.Width].Style.Bg)
}

// The cursor row takes the selection wash instead of the change tint, and
// the cached highlight spans keep their background after the cursor leaves.
func TestPaintActiveRowUsesSelectionWash(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	rows := sampleRows(t)
	del := rowKindIndex(rows, diffreview.RowDelete)
	require.GreaterOrEqual(t, del, 0)
	highlighted := HighlightRows(rows, st)
	surf := Paint(components.DrawContext{Max: components.Size{Width: 80, Height: 8}, Method: xui.WidthUnicode}, Model{
		Theme:       th,
		Styles:      st,
		Rows:        rows,
		Vis:         []Vis{{Kind: VisRow, Doc: del, Active: true}},
		Highlighted: highlighted,
	})
	// The trailing fill takes the selection; the changed words inside the line
	// keep their own block on top of it.
	first := surf.Buffer[1*surf.Size.Width]

	assert.Equal(t, th.SelectionBg.Bg, first.Style.Bg)
	assert.Equal(t, st.Delete.Fg, first.Style.Fg)
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[1*surf.Size.Width+surf.Size.Width-1].Style.Bg)
	if spans := highlighted[del]; len(spans) > 0 {
		assert.NotEqual(t, th.SelectionBg.Bg, spans[0].Style.Bg, "cached span mutated")
	}
}

// A truecolor theme marks changed words with a block that is brighter than
// the row wash; a palette theme has no wash and falls back to reverse video.
func TestInlineMarkFollowsColorDepth(t *testing.T) {
	dark := ThemeStyles(components.DefaultTheme())
	mark := dark.InlineMark(diffreview.RowAdd)
	assert.Equal(t, dark.AddMark, mark.Bg)
	assert.False(t, mark.Reverse)
	assert.NotEqual(t, dark.AddWash, dark.AddMark, "mark must outshine the wash")

	terminal := ThemeStyles(components.TerminalTheme())
	assert.Equal(t, xui.Color{}, terminal.AddWash)
	assert.Equal(t, xui.Color{}, terminal.RowBg(diffreview.RowDelete))
	mark = terminal.InlineMark(diffreview.RowDelete)
	assert.True(t, mark.Reverse)
	assert.Equal(t, xui.Color{}, mark.Bg)
}

// The file header names the change class and the line totals, the way a
// status panel does, so a multi-file diff can be triaged before scrolling.
func TestPaintFileRowStatusAndTotals(t *testing.T) {
	rows := sampleRows(t)
	surf, _ := paintAll(t, rows, components.DefaultTheme())
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "M  main.go")
	assert.Contains(t, text, "+2 -1")
	assert.Contains(t, text, "A  born.go")
	assert.Contains(t, text, "+1")

	modified := rows[rowKindIndex(rows, diffreview.RowFile)]
	assert.Equal(t, diffreview.Stat{Adds: 2, Deletes: 1}, modified.Stat)
}

func TestStatSpansOmitZeroSides(t *testing.T) {
	st := ThemeStyles(components.DefaultTheme())
	joined := func(stat diffreview.Stat) string {
		var s string
		for _, sp := range StatSpans(stat, st) {
			s += sp.Text
		}
		return s
	}
	assert.Equal(t, "+2 -1", joined(diffreview.Stat{Adds: 2, Deletes: 1}))
	assert.Equal(t, "+2", joined(diffreview.Stat{Adds: 2}))
	assert.Equal(t, "-1", joined(diffreview.Stat{Deletes: 1}))
	assert.Empty(t, joined(diffreview.Stat{}))
}

// Hunk headers split their two jobs: the ranges are reference and stay
// muted, the function context is what the eye scans for and takes the accent.
func TestPaintHunkHeaderHierarchy(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	rows := sampleRows(t)
	surf, screen := paintAll(t, rows, th)
	hunk := rowKindIndex(rows, diffreview.RowHunk)
	y := screen[hunk]
	assert.Equal(t, "@", surf.Buffer[y*surf.Size.Width].Char)
	assert.Equal(t, st.Hunk.Fg, surf.Buffer[y*surf.Size.Width].Style.Fg)
}

// An inset caller gets exactly the rect it asked for: the wash fills the rect
// and nothing leaks outside it.
func TestPaintRowInsetFillsOnlyRect(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	rows := sampleRows(t)
	add := rows[rowKindIndex(rows, diffreview.RowAdd)]
	s := components.NewSurface(40, 1, nil)
	PaintRow(&s, 2, 0, 30, RowPaint{Row: add, Gutter: "+", Styles: st}, xui.WidthUnicode)
	assert.Equal(t, xui.Color{}, s.Buffer[0].Style.Bg, "column before the rect")
	assert.Equal(t, xui.Color{}, s.Buffer[1].Style.Bg, "column before the rect")
	assert.Equal(t, st.AddWash, s.Buffer[2].Style.Bg)
	assert.Equal(t, "+", s.Buffer[2].Char)
	assert.Equal(t, st.AddWash, s.Buffer[31].Style.Bg, "last column of the rect")
	assert.Equal(t, xui.Color{}, s.Buffer[32].Style.Bg, "column after the rect")
}

// Side-by-side keeps one gutter per cell and the divider between them, so a
// paired replacement reads as two tinted half-rows on one line.
func TestPaintSideBySideWashAndDivider(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	rows := sampleRows(t)
	sides := diffreview.SideBySideRows(rows)
	var paired diffreview.SideBySideRow
	for _, side := range sides {
		if side.Left >= 0 && side.Right >= 0 && rows[side.Left].Kind == diffreview.RowDelete {
			paired = side
			break
		}
	}
	require.GreaterOrEqual(t, paired.Left, 0, "the replacement must pair")
	require.Equal(t, diffreview.RowDelete, rows[paired.Left].Kind)
	require.Equal(t, diffreview.RowAdd, rows[paired.Right].Kind)

	surf := Paint(components.DrawContext{Max: components.Size{Width: 80, Height: 8}, Method: xui.WidthUnicode}, Model{
		Theme:       th,
		Styles:      st,
		Rows:        rows,
		Vis:         []Vis{{Kind: VisRow, Doc: paired.Left, Side: &paired}},
		Highlighted: HighlightRows(rows, st),
		SideBySide:  true,
	})
	line := func(x int) xui.Cell { return surf.Buffer[surf.Size.Width+x] }
	assert.Equal(t, "5", line(0).Char, "left cell: old line number at column 0")
	assert.Equal(t, st.Delete.Fg, line(0).Style.Fg)
	assert.Equal(t, st.DeleteWash, line(0).Style.Bg)
	assert.Equal(t, "│", line(40).Char)
	assert.Equal(t, "5", line(41).Char, "right cell: new line number at the cell's edge")
	assert.Equal(t, st.Add.Fg, line(41).Style.Fg)
	assert.Equal(t, st.AddWash, line(41).Style.Bg)
	assert.Equal(t, st.AddWash, line(79).Style.Bg, "right cell wash must reach the edge")
}

func TestApplyInlineMarksChangedToken(t *testing.T) {
	code := "foo := oldValue"
	spans := []components.Span{{Text: code, Style: xui.Style{}}}
	out := applyInline(spans, code, []diffreview.InlineSpan{{Start: 7, End: 15}}, xui.Style{Reverse: true})
	require.GreaterOrEqual(t, len(out), 2)
	joined := ""
	for _, sp := range out {
		joined += sp.Text
	}
	assert.Equal(t, code, joined)
}
