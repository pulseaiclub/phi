package codeview

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
)

// testCtxWidth is the pane width the painter tests draw into.
const testCtxWidth = 80

func testCtx(h int) components.DrawContext {
	return components.DrawContext{
		Max:    components.Size{Width: testCtxWidth, Height: h},
		Method: xui.WidthUnicode,
	}
}

// oneDigitGutter is the gutter width for a file with fewer than ten lines.
func oneDigitGutter() int { return 1 + gutterRuleWidth }

func TestPaintRendersTitleGutterAndStatus(t *testing.T) {
	th := components.DefaultTheme()
	lines := []string{"package main", `func main() {`, "}"}
	surf := Paint(testCtx(10), Model{
		Theme:  th,
		Title:  "src/app.go",
		Status: "go" + " · 214 lines",
		Hint:   "esc close · j/k move",
		Path:   "src/app.go",
		Lines:  lines,
	})
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "src/app.go")
	assert.Contains(t, text, "1 │ package main")
	assert.Contains(t, text, "2 │ func main() {")
	assert.Contains(t, text, "go · 214 lines")
	assert.Contains(t, text, "esc close")

	// Title row is background-filled with the title role.
	assert.Equal(t, th.Title.Bg, surf.Buffer[0].Style.Bg)
	// Status row is background-filled with the muted role.
	statusY := surf.Size.Height - 1
	assert.Equal(t, th.Muted.Bg, surf.Buffer[statusY*surf.Size.Width].Style.Bg)
}

func TestPaintGutterAlignsLineNumbers(t *testing.T) {
	lines := make([]string, 12)
	for i := range lines {
		lines[i] = "line " + string(rune('a'+i))
	}
	surf := Paint(testCtx(16), Model{Theme: components.DefaultTheme(), Lines: lines})
	text := components.SurfaceText(surf)
	// Two-digit width: " 1" is right-aligned, "10" fills the gutter.
	assert.Contains(t, text, " 1 │ line a")
	assert.Contains(t, text, "10 │ line j")
}

func TestPaintRespectsScroll(t *testing.T) {
	lines := []string{"line one", "line two", "line three", "line four", "line five"}
	surf := Paint(testCtx(8), Model{
		Theme:  components.DefaultTheme(),
		Lines:  lines,
		Scroll: 3,
	})
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "4 │ line four")
	assert.Contains(t, text, "5 │ line five")
	assert.NotContains(t, text, "1 │ line one")
}

func TestPaintRespectsViewH(t *testing.T) {
	lines := []string{"first", "second", "third", "fourth"}
	surf := Paint(testCtx(12), Model{
		Theme: components.DefaultTheme(),
		Lines: lines,
		ViewH: 2,
	})
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "1 │ first")
	assert.Contains(t, text, "2 │ second")
	assert.NotContains(t, text, "3 │ third")
}

func TestPaintRespectsXScroll(t *testing.T) {
	surf := Paint(testCtx(8), Model{
		Theme:   components.DefaultTheme(),
		Lines:   []string{"0123456789"},
		XScroll: 4,
	})
	text := components.SurfaceText(surf)
	assert.Contains(t, text, "1 │ 456789")
	assert.NotContains(t, text, "0123456789")
}

func TestPaintScrollsWideGlyphsWhole(t *testing.T) {
	surf := Paint(testCtx(8), Model{
		Theme:   components.DefaultTheme(),
		Lines:   []string{"日本語テスト"},
		XScroll: 2,
	})
	text := components.SurfaceText(surf)
	// One full-width glyph leaves per two columns scrolled; no half glyph.
	assert.Contains(t, text, "1 │ 本語テスト")
	assert.NotContains(t, text, "日")
}

func TestPaintSetsCursorOnCursorLine(t *testing.T) {
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "code line"
	}
	surf := Paint(testCtx(12), Model{
		Theme:      components.DefaultTheme(),
		Lines:      lines,
		Scroll:     5,
		CursorLine: 8,
		CursorCol:  3,
	})
	require.NotNil(t, surf.Cursor)
	assert.Equal(t, 4, surf.Cursor.Y, "cursor row follows scroll")
	assert.Equal(t, 5+3, surf.Cursor.X, "cursor col follows the gutter")
}

func TestPaintDropsCursorWhenScrolledOut(t *testing.T) {
	th := components.DefaultTheme()
	lines := []string{"alpha", "bravo", "charlie"}
	surf := Paint(testCtx(8), Model{
		Theme:      th,
		Lines:      lines,
		Scroll:     2,
		CursorLine: 0,
		CursorCol:  0,
	})
	assert.Nil(t, surf.Cursor, "caret above the viewport is not exposed")

	off := Paint(testCtx(8), Model{
		Theme:      th,
		Lines:      lines,
		CursorLine: 0,
		CursorCol:  0,
		XScroll:    10,
	})
	assert.Nil(t, off.Cursor, "caret scrolled off the left edge is not exposed")
}

func TestPaintCursorLineCarriesWash(t *testing.T) {
	th := components.DefaultTheme()
	surf := Paint(testCtx(8), Model{
		Theme:      th,
		Lines:      []string{"alpha", "bravo", "charlie"},
		CursorLine: 1,
	})
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[2*surf.Size.Width].Style.Bg, "cursor row washed")
	assert.NotEqual(t, th.SelectionBg.Bg, surf.Buffer[1*surf.Size.Width].Style.Bg, "other rows plain")
}

func TestApplyMatchesSplitsSpansAtRangeBounds(t *testing.T) {
	code := xui.Style{Fg: xui.IndexedColor(2)}
	spans := []components.Span{
		{Text: "one ", Style: code},
		{Text: "needle tail", Style: code},
	}
	wash := xui.Style{Fg: xui.IndexedColor(9), Bg: xui.IndexedColor(11)}

	// A range inside one span cuts it in three.
	got := ApplyMatches(spans, [][2]int{{4, 10}}, wash)
	require.Len(t, got, 3)
	assert.Equal(t, "one ", got[0].Text)
	assert.Equal(t, "needle", got[1].Text)
	assert.Equal(t, wash, got[1].Style)
	assert.Equal(t, " tail", got[2].Text)
	assert.Equal(t, code, got[2].Style)

	// A range straddling two spans cuts both at the boundary.
	got = ApplyMatches(spans, [][2]int{{2, 8}}, wash)
	require.Len(t, got, 4)
	assert.Equal(t, "on", got[0].Text)
	assert.Equal(t, code, got[0].Style)
	assert.Equal(t, "e ", got[1].Text)
	assert.Equal(t, wash, got[1].Style)
	assert.Equal(t, "need", got[2].Text)
	assert.Equal(t, wash, got[2].Style)
	assert.Equal(t, "le tail", got[3].Text)

	// No ranges: the spans come back untouched.
	assert.Equal(t, spans, ApplyMatches(spans, nil, wash))
}

// A cut between a base and its combining marks would paint the mark as a lone
// cluster in its own cell and shift the rest of the line right; a cut that
// starts on the mark slices the cluster the same way. Cuts snap to the
// cluster instead: ends grow over the marks, starts retreat under the base.
func TestApplyMatchesKeepsCombiningMarksWithTheBase(t *testing.T) {
	code := xui.Style{Fg: xui.IndexedColor(2)}
	wash := xui.Style{Fg: xui.IndexedColor(9)}
	spans := []components.Span{{Text: "e\u0301x", Style: code}}

	// A hit on "e" carries the mark instead of orphaning it.
	got := ApplyMatches(spans, [][2]int{{0, 1}}, wash)
	require.Len(t, got, 2)
	assert.Equal(t, "e\u0301", got[0].Text, "the mark stays with its base")
	assert.Equal(t, wash, got[0].Style)
	assert.Equal(t, "x", got[1].Text)
	assert.Equal(t, code, got[1].Style)

	// A hit starting on the mark washes the whole cluster.
	got = ApplyMatches(spans, [][2]int{{1, 3}}, wash)
	require.Len(t, got, 2)
	assert.Equal(t, "e\u0301", got[0].Text)
	assert.Equal(t, wash, got[0].Style)
	assert.Equal(t, "x", got[1].Text)
}

// Chroma rewrites bytes it cannot decode — an invalid byte becomes U+FFFD —
// so the highlighted spans differ from the raw line and the raw line's
// offsets point at painted bytes that are not the hit. Ranges must come from
// the text being painted.
func TestPaintMatchWashesThePaintedTextNotTheRawLine(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	line := "// \xff needle"
	hl := Highlight("main.go", []string{line}, st)
	surf := Paint(testCtx(20), Model{
		Theme:     th,
		Lines:     []string{line},
		Highlight: hl,
		Match:     "needle",
	})
	gutter := oneDigitGutter()
	row := surf.Size.Width // scroll 0: the first body row
	// Display columns: "// " fills 0-2, the U+FFFD cell is 3, needle starts at 5.
	assert.Equal(t, "\uFFFD", surf.Buffer[row+gutter+3].Char, "the invalid byte paints whole")
	assert.Equal(t, "n", surf.Buffer[row+gutter+5].Char, "the needle paints where the spans put it")
	assert.Equal(t, st.Search.Bg, surf.Buffer[row+gutter+5].Style.Bg, "the wash lands on the needle")
	assert.NotEqual(t, st.Search.Bg, surf.Buffer[row+gutter+4].Style.Bg, "the space before it stays plain")
}

// Clusters snap one by one: a cut that only touches boundaries stays put, and
// one cluster's run never bleeds into its neighbor's wash.
func TestApplyMatchesSnapsEachClusterOnItsOwn(t *testing.T) {
	code := xui.Style{Fg: xui.IndexedColor(2)}
	wash := xui.Style{Fg: xui.IndexedColor(9)}
	// bytes: e(0) mark(1,2) space(3) f(4) mark(5,6) space(7) x(8)
	spans := []components.Span{{Text: "e\u0301 f\u0301 x", Style: code}}
	got := ApplyMatches(spans, [][2]int{{2, 3}, {4, 5}}, wash)
	require.Len(t, got, 4)
	assert.Equal(t, "e\u0301", got[0].Text, "a start on the mark pulls under its base")
	assert.Equal(t, wash, got[0].Style)
	assert.Equal(t, " ", got[1].Text, "the boundary between clusters stays a boundary")
	assert.Equal(t, code, got[1].Style)
	assert.Equal(t, "f\u0301", got[2].Text, "an end on the mark grows to the cluster tail")
	assert.Equal(t, wash, got[2].Style)
	assert.Equal(t, " x", got[3].Text)
	assert.Equal(t, code, got[3].Style)
}

// The painted row keeps the no-search layout when the query cuts a cluster.
func TestPaintMatchKeepsGraphemeColumns(t *testing.T) {
	line := "e\u0301x"
	plain := Paint(testCtx(8), Model{Theme: components.DefaultTheme(), Lines: []string{line}})
	washed := Paint(testCtx(8), Model{Theme: components.DefaultTheme(), Lines: []string{line}, Match: "e"})
	gutter := oneDigitGutter()
	row := plain.Size.Width // scroll 0: the first body row
	assert.Equal(t, "e\u0301", washed.Buffer[row+gutter].Char, "the cluster paints as one cell")
	assert.Equal(t, "x", washed.Buffer[row+gutter+1].Char,
		"x keeps its column: the mark never becomes its own cell")
	assert.Equal(t, "x", plain.Buffer[row+gutter+1].Char, "washing does not shift the row")
}

// A live query washes its hits in the body, and the wash survives the cursor
// line's own background so the caret row never hides the hit.
func TestPaintMatchWashesHits(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	surf := Paint(testCtx(10), Model{
		Theme:      th,
		Lines:      []string{"one needle two needle end", "no hits here"},
		CursorLine: 0,
		Match:      "needle",
	})
	row := surf.Size.Width // scroll 0: first body row
	gutter := oneDigitGutter()
	hit := func(col int) xui.Cell { return surf.Buffer[row+gutter+col] }
	assert.Equal(t, "n", hit(4).Char)
	assert.Equal(t, st.Search.Bg, hit(4).Style.Bg, "first hit washed")
	assert.Equal(t, st.Search.Bg, hit(15).Style.Bg, "second hit washed")
	assert.Equal(t, "o", hit(13).Char)
	assert.NotEqual(t, st.Search.Bg, hit(13).Style.Bg, "columns outside the query keep the row style")
	assert.Equal(t, th.SelectionBg.Bg, hit(0).Style.Bg, "the caret row keeps its wash between hits")
}

func TestPaintMatchFoldWashesCaseInsensitive(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)
	base := Model{Theme: th, Lines: []string{"a NEEDLE here"}, Match: "needle"}
	cell := func(fold bool) xui.Cell {
		base.MatchFold = fold
		surf := Paint(testCtx(10), base)
		return surf.Buffer[surf.Size.Width+oneDigitGutter()+3] // the first hit's column
	}
	assert.Equal(t, st.Search.Bg, cell(true).Style.Bg, "folded washes NEEDLE")
	assert.NotEqual(t, st.Search.Bg, cell(false).Style.Bg,
		"without the fold flag an exact-case query leaves the line alone")
}

func TestPaintSelectionHighlightsRange(t *testing.T) {
	th := components.DefaultTheme()
	surf := Paint(testCtx(10), Model{
		Theme:      th,
		Lines:      []string{"alpha", "bravo", "charlie", "delta"},
		CursorLine: 2,
		Selecting:  true,
		SelStart:   components.Point{X: 1, Y: 1},
		SelEnd:     components.Point{X: 3, Y: 3},
	})
	gutterW := oneDigitGutter()
	row := func(line int) int { return 1 + line } // scroll = 0

	// First selected line starts at the anchor column.
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[row(1)*surf.Size.Width+gutterW+1].Style.Bg)
	assert.NotEqual(t, th.SelectionBg.Bg, surf.Buffer[row(1)*surf.Size.Width+gutterW].Style.Bg)
	// Interior line runs edge to edge, gutter included.
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[row(2)*surf.Size.Width].Style.Bg)
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[row(2)*surf.Size.Width+surf.Size.Width-1].Style.Bg)
	// Last selected line stops at the cursor column.
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[row(3)*surf.Size.Width+gutterW+3].Style.Bg)
	assert.NotEqual(t, th.SelectionBg.Bg, surf.Buffer[row(3)*surf.Size.Width+gutterW+4].Style.Bg)
	// Lines outside the range stay clean.
	assert.NotEqual(t, th.SelectionBg.Bg, surf.Buffer[row(0)*surf.Size.Width].Style.Bg)
}

func TestPaintSelectionSurvivesScroll(t *testing.T) {
	th := components.DefaultTheme()
	surf := Paint(testCtx(8), Model{
		Theme:     th,
		Lines:     []string{"alpha", "bravo", "charlie", "delta", "echo"},
		Selecting: true,
		SelStart:  components.Point{X: 0, Y: 0},
		SelEnd:    components.Point{X: 2, Y: 4},
		Scroll:    2,
	})
	// Lines 0-1 are above the viewport, so the first visible row is interior.
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[1*surf.Size.Width].Style.Bg)
	// The last selected line ends at the anchor column (line 4 -> row 3).
	gutterW := oneDigitGutter()
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[3*surf.Size.Width+gutterW+2].Style.Bg)
	assert.NotEqual(t, th.SelectionBg.Bg, surf.Buffer[3*surf.Size.Width+gutterW+3].Style.Bg)
}

func TestPaintEmptyFileShowsPlaceholder(t *testing.T) {
	surf := Paint(testCtx(8), Model{
		Theme: components.DefaultTheme(),
		Lines: nil,
		Empty: "empty file",
	})
	assert.Contains(t, components.SurfaceText(surf), "empty file")
	assert.Nil(t, surf.Cursor)
}

// The status yields to the hint on a narrow pane instead of being overwritten
// by it: both stay legible, the hint whole.
func TestPaintStatusYieldsToHint(t *testing.T) {
	m := Model{
		Theme: components.DefaultTheme(), Title: "t", Status: "mermaid source · 2 lines", Hint: "esc close · s source",
	}
	assert.Contains(t, components.SurfaceText(Paint(testCtx(6), m)), "mermaid source · 2 lines")

	narrow := Paint(components.DrawContext{Max: components.Size{Width: 40, Height: 6}, Method: xui.WidthUnicode}, m)
	status := statusRow(t, narrow)
	assert.Contains(t, status, "mermaid source", "the status keeps the columns left to it")
	assert.Contains(t, status, "esc close · s source", "the hint is shown whole, right-aligned")
	assert.NotContains(t, status, "2 lines", "the status, not the hint, gave way")

	// A hint wider than the row is dropped; the status keeps its half.
	wide := Paint(components.DrawContext{Max: components.Size{Width: 30, Height: 6}, Method: xui.WidthUnicode}, Model{
		Theme:  components.DefaultTheme(),
		Title:  "t",
		Status: "mermaid source · 2 lines",
		Hint:   "esc close · s source · c copy · j/k scroll · h/l pan",
	})
	status = statusRow(t, wide)
	assert.Contains(t, status, "mermaid source")
	assert.NotContains(t, status, "h/l pan")
}

// statusRow returns the painted status row: the last row of the surface.
func statusRow(t *testing.T, s components.Surface) string {
	t.Helper()
	y := s.Size.Height - 1
	var b strings.Builder
	for x := 0; x < s.Size.Width; {
		c := s.Buffer[y*s.Size.Width+x]
		b.WriteString(c.Char)
		x += max(int(c.Width), 1)
	}
	return b.String()
}

func TestPaintHelpRendersThemedPowerlineSegments(t *testing.T) {
	th := components.DefaultTheme()
	surf := Paint(testCtx(6), Model{
		Theme:  th,
		Status: "main.go:1:1",
		Help:   []Hint{{Key: "j/k", Action: "MOVE"}, {Key: "esc", Action: "CLOSE"}},
	})
	row := statusRow(t, surf)
	assert.Contains(t, row, "main.go:1:1")
	assert.Contains(t, row, " j/k MOVE "+helpArrow+" esc CLOSE "+helpArrow)
	assert.NotContains(t, row, "</>")
	start := xui.StringWidth(row, xui.WidthUnicode) - 1 - helpWidth(
		[]Hint{{Key: "j/k", Action: "MOVE"}, {Key: "esc", Action: "CLOSE"}},
		false,
		xui.WidthUnicode,
	)

	y := surf.Size.Height - 1
	moveX := strings.Index(row, "j/k")
	require.NotEqual(t, -1, moveX)
	move := surf.Buffer[y*surf.Size.Width+moveX]
	assert.Equal(t, helpBg(th.SelectionBg.Bg), move.Style.Bg)
	assert.Equal(t, th.ToolName.Fg, move.Style.Fg)
	assert.True(t, move.Style.Bold)
	arrowX := start + helpWidth([]Hint{{Key: "j/k", Action: "MOVE"}}, false, xui.WidthUnicode) - 1
	arrow := surf.Buffer[y*surf.Size.Width+arrowX]
	assert.Equal(t, helpArrow, arrow.Char)
	assert.Equal(t, th.Muted.Fg, arrow.Style.Fg)
	assert.Equal(t, helpBg(th.SelectionBg.Bg), arrow.Style.Bg)
	label := surf.Buffer[y*surf.Size.Width+strings.Index(row, "MOVE")]
	assert.True(t, label.Style.Bold)
	keyGap := surf.Buffer[y*surf.Size.Width+moveX-1]
	assert.Equal(t, " ", keyGap.Char)
}

func TestPaintHelpCompactsThenDropsWholeSegments(t *testing.T) {
	hints := []Hint{
		{Key: "j/k", Action: "MOVE"},
		{Key: "/", Action: "FIND"},
		{Key: "esc", Action: "CLOSE"},
	}
	start, compact := helpLayout(20, 8, hints, xui.WidthUnicode)
	assert.Equal(t, 2, start)
	assert.True(t, compact)
	ctx := components.DrawContext{Max: components.Size{Width: 12, Height: 6}, Method: xui.WidthUnicode}
	surf := Paint(ctx, Model{Theme: components.DefaultTheme(), Help: hints})
	row := statusRow(t, surf)
	assert.Contains(t, row, "esc")
	assert.NotContains(t, row, "CLOSE", "compact mode drops the action label")
	assert.NotContains(t, row, "</>")

	ctx.Max.Width = 12
	surf = Paint(ctx, Model{Theme: components.DefaultTheme(), Status: "main.go", Help: hints})
	row = statusRow(t, surf)
	assert.Contains(t, row, "esc", "close remains when no other shortcut fits: %q", row)
	assert.NotContains(t, row, "CLOSE")
	assert.NotContains(t, row, "j/k")
	assert.NotContains(t, row, "FIND")
	assert.Equal(t, helpArrow, surf.Buffer[(surf.Size.Height-1)*surf.Size.Width+surf.Size.Width-2].Char,
		"the separator reaches the terminal edge")
}

func TestPaintHelpHasShortCloseForVeryNarrowScreens(t *testing.T) {
	hints := []Hint{{Key: "esc", Action: "CLOSE"}, {Key: "q", Action: "QUIT"}}
	ctx := components.DrawContext{Max: components.Size{Width: 12, Height: 6}, Method: xui.WidthUnicode}
	row := statusRow(t, Paint(ctx, Model{Theme: components.DefaultTheme(), Help: hints}))
	assert.Contains(t, row, " q ")
	assert.NotContains(t, row, "esc")
}

func TestPaintHelpUsesReadableANSIColors(t *testing.T) {
	th := components.TerminalTheme()
	surf := Paint(testCtx(6), Model{
		Theme: th,
		Help:  []Hint{{Key: "esc", Action: "CLOSE"}},
	})
	row := statusRow(t, surf)
	keyX := strings.Index(row, "esc")
	require.NotEqual(t, -1, keyX)
	cell := surf.Buffer[(surf.Size.Height-1)*surf.Size.Width+keyX]
	assert.Equal(t, xui.IndexedColor(238), cell.Style.Bg)
	assert.Equal(t, xui.IndexedColor(0), cell.Style.Fg)
}

func TestPaintFallsBackToDefaultHint(t *testing.T) {
	surf := Paint(testCtx(8), Model{
		Theme: components.DefaultTheme(),
		Lines: []string{"package main"},
	})
	assert.Contains(t, components.SurfaceText(surf), "j/k move")
}

func TestPaintHelpUsesNeutralBackgroundAcrossThemes(t *testing.T) {
	th := components.PinkTheme()
	surf := Paint(testCtx(6), Model{
		Theme: th,
		Help:  []Hint{{Key: "esc", Action: "CLOSE"}},
	})
	row := statusRow(t, surf)
	keyX := strings.Index(row, "esc")
	require.NotEqual(t, -1, keyX)
	cell := surf.Buffer[(surf.Size.Height-1)*surf.Size.Width+keyX]
	assert.Equal(t, helpBg(th.SelectionBg.Bg), cell.Style.Bg)
	assert.Equal(t, th.ToolName.Fg, cell.Style.Fg)
}

func TestAlternateHelpBgAdjustsPaletteAndLightColors(t *testing.T) {
	assert.Equal(t, xui.IndexedColor(12), alternateHelpBg(xui.IndexedColor(4)))
	assert.Equal(t, xui.IndexedColor(4), alternateHelpBg(xui.IndexedColor(12)))
	light := alternateHelpBg(xui.RGBColor(0xcc, 0xcc, 0xcc))
	assert.Less(t, light.R, uint8(0xcc), "a light segment gets a darker alternate")
}

func TestSkipColsNoopOnZero(t *testing.T) {
	spans := []components.Span{{Text: "abc"}}
	assert.Equal(t, spans, skipCols(spans, 0, xui.WidthUnicode))
}

func TestClipSpansKeepsWideGlyphWhole(t *testing.T) {
	spans := []components.Span{{Text: "日本語"}}
	got := clipSpans(spans, 3, xui.WidthUnicode)
	require.Len(t, got, 1)
	assert.Equal(t, "日", got[0].Text, "a wide glyph is never split")
}

func TestClipSpansZeroWidth(t *testing.T) {
	assert.Nil(t, clipSpans([]components.Span{{Text: "abc"}}, 0, xui.WidthUnicode))
}

func TestPaintWideGlyphLineRendersContiguous(t *testing.T) {
	surf := Paint(testCtx(8), Model{
		Theme: components.DefaultTheme(),
		Lines: []string{"// 日本語テスト"},
	})
	assert.Contains(t, components.SurfaceText(surf), "│ // 日本語テスト")
}

// A caller that passes its own Styles gets exactly those colors: the palette is
// the tuning knobs for this pane, not a derived read-only view of the theme.
func TestPaintUsesCallerStyles(t *testing.T) {
	styles := ThemeStyles(components.DefaultTheme())
	styles.Row = xui.Style{Fg: xui.RGBColor(0x11, 0x22, 0x33)}
	styles.Gutter = xui.Style{Fg: xui.RGBColor(0x44, 0x55, 0x66)}

	surf := Paint(testCtx(6), Model{
		Theme:  components.DefaultTheme(),
		Styles: styles,
		Lines:  []string{"package main"},
	})

	body := surf.Buffer[1*surf.Size.Width+oneDigitGutter()]
	assert.Equal(t, styles.Row.Fg, body.Style.Fg, "code text uses the caller's row style")
	assert.Equal(
		t,
		styles.Gutter.Fg,
		surf.Buffer[1*surf.Size.Width].Style.Fg,
		"line numbers use the caller's gutter style",
	)
}

func TestPaintDoesNotMutateCachedHighlightSpans(t *testing.T) {
	lines := []string{
		"package main",
		"",
		`func main() { println("hi") }`,
	}
	th := components.DefaultTheme()
	highlighted := Highlight("main.go", lines, ThemeStyles(th))
	require.NotEmpty(t, highlighted)
	cached := highlighted[0]
	before := append([]components.Span(nil), cached...)

	ctx := testCtx(8)
	_ = Paint(ctx, Model{Theme: th, Title: "main.go", Lines: lines, Highlight: highlighted, CursorLine: 0})
	_ = Paint(ctx, Model{Theme: th, Title: "main.go", Lines: lines, Highlight: highlighted, CursorLine: 2})

	got := highlighted[0]
	require.Len(t, got, len(before))
	for i := range got {
		assert.Equal(t, before[i].Style.Bg, got[i].Style.Bg, "span %d bg mutated", i)
		assert.Equal(t, before[i].Style.Fg, got[i].Style.Fg, "span %d fg mutated", i)
	}
}

func TestPaintUsesHighlightSpans(t *testing.T) {
	lines := []string{"package main"}
	th := components.DefaultTheme()
	highlighted := Highlight("main.go", lines, ThemeStyles(th))
	require.NotEmpty(t, highlighted)
	surf := Paint(testCtx(8), Model{
		Theme:     th,
		Lines:     lines,
		Highlight: highlighted,
	})
	gutterW := oneDigitGutter()
	cell := surf.Buffer[1*surf.Size.Width+gutterW]
	assert.Equal(t, "p", cell.Char)
	assert.Equal(t, th.ToolName.Fg, cell.Style.Fg)
}

// Cutting inside a wide glyph must keep it whole without eating the head of the
// following spans: that used to delete characters from the middle of the line.
func TestSkipColsKeepsFollowingSpansIntact(t *testing.T) {
	spans := []components.Span{{Text: "日本"}, {Text: "abc"}}
	got := skipCols(spans, 1, xui.WidthUnicode)
	var b strings.Builder
	for _, sp := range got {
		b.WriteString(sp.Text)
	}
	assert.Equal(t, "日本abc", b.String())
}

func TestSkipColsDropsWholeNarrowSpans(t *testing.T) {
	spans := []components.Span{{Text: "ab"}, {Text: "cd"}}
	got := skipCols(spans, 3, xui.WidthUnicode)
	var b strings.Builder
	for _, sp := range got {
		b.WriteString(sp.Text)
	}
	assert.Equal(t, "d", b.String())
}

func TestCursorDroppedPastLastLine(t *testing.T) {
	surf := Paint(testCtx(12), Model{
		Theme:      components.DefaultTheme(),
		Lines:      []string{"package main"},
		CursorLine: 99,
	})
	assert.Nil(t, surf.Cursor)
}

// A selection must not bleed below the body into rows that hold no line text.
func TestSelectionClipsToBodyHeight(t *testing.T) {
	th := components.DefaultTheme()
	surf := Paint(testCtx(12), Model{
		Theme:      th,
		Lines:      []string{"one", "two", "three", "four", "five"},
		ViewH:      2,
		Selecting:  true,
		SelStart:   components.Point{X: 0, Y: 0},
		SelEnd:     components.Point{X: 3, Y: 4},
		CursorLine: 0,
	})
	bodyLast := 2 // rows 1..ViewH
	assert.Equal(t, th.SelectionBg.Bg, surf.Buffer[1*surf.Size.Width].Style.Bg)
	assert.NotEqual(t, th.SelectionBg.Bg, surf.Buffer[(bodyLast+1)*surf.Size.Width].Style.Bg)
}

// A document without line numbers (a drawing) starts at column 0, carries
// no gutter rule, and with CursorLine -1 shows neither caret nor row wash.
func TestPaintNoGutterAndNoCursor(t *testing.T) {
	th := components.DefaultTheme()
	lines := []string{"┌───┐    ", "│ A │───►│ B │"}
	surf := Paint(testCtx(6), Model{
		Theme: th, Title: "draw · wiring", Lines: lines,
		CursorLine: -1, NoGutter: true,
	})
	require.Equal(t, "┌", surf.Buffer[testCtxWidth*1+0].Char, "text starts at column 0")
	text := components.SurfaceText(surf)
	assert.NotContains(t, text, "│ 1", "no line number")
	assert.NotContains(t, text, "1 │", "no gutter rule")
	assert.Nil(t, surf.Cursor, "no caret")
	for x := range testCtxWidth {
		assert.Equal(t, th.Foreground.Bg, surf.Buffer[testCtxWidth*1+x].Style.Bg, "no row wash at column %d", x)
	}
}
