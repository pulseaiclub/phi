package codeview

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/util/codesearch"
)

// Model is everything the painter needs for one frame of the file viewer.
// Mirror of diffview.Model with a single indexed document instead of diff rows.
type Model struct {
	Theme      components.Theme
	Styles     Styles                    // zero value → ThemeStyles(Theme)
	Title      string                    // e.g. "src/app.go"
	Status     string                    // left status text, e.g. "src/app.go:3:1 · 214 lines"
	Hint       string                    // plain key hint line; Help takes precedence when set
	Help       []Hint                    // arrow-style shortcuts, most important first
	Path       string                    // file path used for syntax detection (lexers.Match)
	Lines      []string                  // raw file lines without trailing newline
	Highlight  map[int][]components.Span // by line index; nil = plain
	CursorLine int                       // 0-based line index of the cursor; -1 hides it
	NoGutter   bool                      // no line numbers: text starts at column 0
	CursorCol  int                       // 0-based display column
	Match      string                    // literal query to wash in the body; "" = none
	MatchFold  bool                      // wash q case-insensitively (smartcase folded the query)
	Scroll     int                       // first visible line index
	XScroll    int                       // horizontal column offset
	ViewH      int                       // body height in rows (0 = derive from ctx.Max.Height-2)
	Selecting  bool
	SelStart   components.Point // anchor (Y = line index, X = display col)
	SelEnd     components.Point
	Empty      string // shown when Lines is empty
}

// Hint is one key and its action in the arrow-style shortcut ribbon.
type Hint struct {
	Key    string
	Action string
}

const (
	defaultTitle = "file"
	defaultHint  = "esc close" + chrome.Sep + "j/k move" + chrome.Sep + "gg/G top/bottom"
	// gutterRule separates the right-aligned line number from the code. The
	// width is a separate constant: len(gutterRule) counts bytes, not cells.
	gutterRule      = " │ "
	gutterRuleWidth = 3
)

// Paint draws the full-screen file view.
func Paint(ctx components.DrawContext, m Model) components.Surface {
	w, h := ctx.Max.Width, ctx.Max.Height
	if w < 1 {
		w = 80
	}
	if h < 1 {
		h = 24
	}
	s := components.NewSurface(w, h, nil)
	th := m.Theme
	if m.Styles.IsZero() {
		m.Styles = ThemeStyles(th)
	}
	st := m.Styles
	method := ctx.Method

	fillRow(&s, 0, w, th.Title)
	title := m.Title
	if title == "" {
		title = m.Path
	}
	if title == "" {
		title = defaultTitle
	}
	s.Print(1, 0, components.TruncateToWidth(title, w-2, method), th.TitleOrForeground(), method)

	// A document without line numbers (a drawing) starts at column 0.
	numW, gutterW := 0, 0
	if !m.NoGutter {
		numW = lineNumberWidth(len(m.Lines))
		gutterW = numW + gutterRuleWidth
	}
	bodyH := m.ViewH
	if bodyH <= 0 {
		bodyH = h - 2
	}
	bodyH = max(min(bodyH, h-2), 1)
	scroll := clampScroll(m.Scroll, len(m.Lines))

	if len(m.Lines) == 0 {
		if m.Empty != "" {
			s.Print(1, 2, components.TruncateToWidth(m.Empty, w-2, method), th.Muted, method)
		}
	} else {
		y := 1
		for line := scroll; line < len(m.Lines) && y < 1+bodyH && y < h-1; line, y = line+1, y+1 {
			paintLine(&s, y, w, m, st, line, gutterW, numW, method)
		}
	}

	PaintStatus(&s, w, h, m, method)

	if m.Selecting {
		paintSelection(&s, m, scroll, gutterW, bodyH)
	}
	if len(m.Lines) > 0 {
		paintCursor(&s, m, w, scroll, gutterW, bodyH)
	}
	return s
}

func paintLine(
	s *components.Surface,
	y, w int,
	m Model,
	st Styles,
	line, gutterW, numW int,
	method xui.WidthMethod,
) {
	base := st.row(line == m.CursorLine)
	fillRow(s, y, w, base)
	if numW > 0 {
		paintGutter(s, y, numW, line+1, st, base, method)
	}
	codeW := w - gutterW
	if codeW < 1 {
		return
	}
	spans := m.Highlight[line]
	if len(spans) == 0 {
		spans = []components.Span{{Text: m.Lines[line], Style: base}}
	} else {
		// Copy before touching Bg: callers cache Highlight across frames.
		spans = append([]components.Span(nil), spans...)
		if line == m.CursorLine {
			for i := range spans {
				spans[i].Style.Bg = base.Bg
			}
		}
	}
	if m.Match != "" {
		// After the cursor-line wash so hits stay visible on the caret row.
		// Ranges come from the spans' text, not the raw line: a highlighter
		// may rewrite bytes (an invalid byte becomes U+FFFD) and move the
		// painted offsets.
		spans = ApplyMatches(spans, codesearch.Ranges(spansText(spans), m.Match, m.MatchFold), st.Search)
	}
	if m.XScroll > 0 {
		spans = skipCols(spans, m.XScroll, method)
	}
	components.PaintSpans(s, gutterW, y, clipSpans(spans, codeW, method), method)
}

// ApplyMatches splits spans at match byte ranges and washes the pieces inside
// them. Ranges must be byte offsets into the spans' concatenated text —
// codesearch.Ranges over the same text the spans paint. Ranges that no span
// covers simply stay unpainted. Shared by the code and diff painters.
func ApplyMatches(spans []components.Span, ranges [][2]int, st xui.Style) []components.Span {
	if len(ranges) == 0 {
		return spans
	}
	// A cut mid-cluster would repaint a mark as its own cell and shift the
	// rest of the row, so cuts land on cluster boundaries before splitting.
	ranges = snapClusters(spansText(spans), ranges)
	out := make([]components.Span, 0, len(spans)+len(ranges))
	off := 0 // bytes consumed by the spans handed to the loop so far
	ri := 0
	for _, sp := range spans {
		start, end := off, off+len(sp.Text)
		off = end
		for ri < len(ranges) && ranges[ri][1] <= start {
			ri++
		}
		cur := start
		for ri < len(ranges) && ranges[ri][0] < end {
			s, e := max(ranges[ri][0], cur), min(ranges[ri][1], end)
			if s > cur {
				out = append(out, components.Span{Text: sp.Text[cur-start : s-start], Style: sp.Style})
			}
			out = append(out, components.Span{Text: sp.Text[s-start : e-start], Style: st})
			cur = e
			if ranges[ri][1] > end {
				break // the range runs into the next span
			}
			ri++
		}
		if cur < end {
			out = append(out, components.Span{Text: sp.Text[cur-start:], Style: sp.Style})
		}
	}
	return out
}

// snapClusters pulls a start sitting on a mark back under its base and grows
// an end over the marks it lands in, so a painted cut never splits a cluster:
// a lone mark paints into a cell of its own and shifts the rest of the row.
// Engine hit positions are untouched — this only widens what a cut washes,
// and ranges stay non-overlapping. One scan per boundary keeps the cost
// linear in the line even when every hit sits in one long mark run.
func snapClusters(text string, ranges [][2]int) [][2]int {
	out := make([][2]int, len(ranges))
	copy(out, ranges)
	si, ei := 0, 0 // next range for the start pass and the end pass
	for pos := 0; pos < len(text); {
		cs := pos // cluster base
		r, w := utf8.DecodeRuneInString(text[pos:])
		pos += w
		if !isMark(r) { // carry the marks that follow the base
			for pos < len(text) {
				m, mw := utf8.DecodeRuneInString(text[pos:])
				if !isMark(m) {
					break
				}
				pos += mw
			}
		}
		ce := pos // cluster tail; a lone mark is a cluster of its own
		for si < len(out) && out[si][0] < ce {
			if out[si][0] > cs {
				out[si][0] = cs // a start inside the cluster sits on a mark
			}
			si++
		}
		for ei < len(out) && out[ei][1] <= cs {
			ei++ // ended on or before this cluster: already a clean boundary
		}
		if ei < len(out) && out[ei][1] < ce {
			out[ei][1] = ce // an end inside the cluster takes its marks along
			ei++
		}
	}
	return out
}

// isMark is the extend set xui.FirstGrapheme clusters over.
func isMark(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Mc, r)
}

// spansText is the spans' concatenated text: the coordinates ranges speak.
func spansText(spans []components.Span) string {
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// paintGutter writes the right-aligned 1-based line number and the rule that
// separates it from the code. Number and rule carry different styles, so they
// are painted as two runs; total width is numW + gutterRuleWidth. Both inherit
// the row wash so a cursor line does not break at the gutter.
func paintGutter(
	s *components.Surface,
	y, numW, num int,
	st Styles,
	row xui.Style,
	method xui.WidthMethod,
) {
	text := strconv.Itoa(num)
	s.Print(numW-len(text), y, text, st.gutter(row), method)
	s.Print(numW, y, gutterRule, st.rule(row), method)
}

// PaintStatus paints a status line, including the shared shortcut ribbon.
// Other full-screen viewers use it to keep the same layout and degradation.
func PaintStatus(s *components.Surface, w, h int, m Model, method xui.WidthMethod) {
	helpStyles := ThemeStyles(m.Theme)
	m.Styles.HelpBg = helpStyles.HelpBg
	m.Styles.HelpAltBg = helpStyles.HelpAltBg
	paintStatus(s, w, h, m, method)
}

func paintStatus(s *components.Surface, w, h int, m Model, method xui.WidthMethod) {
	th := m.Theme
	statusY := h - 1
	fillRow(s, statusY, w, th.Muted)
	statusMax := w / 2
	if len(m.Help) == 0 {
		hint := plainHint(m)
		hw := xui.StringWidth(hint, method)
		if hw < w-2 {
			statusMax = min(statusMax, max(w-hw-3, 1))
			status := components.TruncateToWidth(m.Status, statusMax, method)
			s.Print(1, statusY, status, th.Muted, method)
			s.Print(w-1-hw, statusY, hint, th.Muted, method)
			return
		}
	} else {
		status := components.TruncateToWidth(m.Status, statusMax, method)
		start, compact := helpLayout(w, xui.StringWidth(status, method), m.Help, method)
		if start < len(m.Help) {
			hw := helpWidth(m.Help[start:], compact, method)
			statusMax = min(statusMax, max(w-hw-3, 0))
			status = components.TruncateToWidth(m.Status, statusMax, method)
			s.Print(1, statusY, status, th.Muted, method)
			paintHelp(s, w, statusY, m, start, compact, method)
			return
		}
	}
	s.Print(1, statusY, components.TruncateToWidth(m.Status, statusMax, method), th.Muted, method)
}

func plainHint(m Model) string {
	if m.Hint != "" {
		return m.Hint
	}
	return defaultHint
}

const helpArrow = "›"

// helpLayout follows Zellij's compact-before-clipping rule: fit the longest
// full-label suffix first, otherwise fit the longest key-only suffix. Close
// stays rightmost, so it is the final segment to disappear.
func helpLayout(w, statusW int, hints []Hint, method xui.WidthMethod) (start int, compact bool) {
	for _, short := range []bool{false, true} {
		for i := range hints {
			if helpWidth(hints[i:], short, method) <= w-statusW-3 {
				return i, short
			}
		}
	}
	if len(hints) > 0 && helpWidth(hints[len(hints)-1:], true, method) <= w-2 {
		return len(hints) - 1, true
	}
	return len(hints), true
}

// paintHelp draws quiet, single-separated shortcut groups. Less important
// leading shortcuts drop away on narrow screens; no partial labels.
func paintHelp(s *components.Surface, w, y int, m Model, start int, compact bool, method xui.WidthMethod) {
	baseBg := m.Styles.HelpBg
	if baseBg.Kind == 0 {
		baseBg = xui.IndexedColor(238)
	}
	altBg := m.Styles.HelpAltBg
	if altBg.Kind == 0 {
		altBg = alternateHelpBg(baseBg)
	}
	key := m.Theme.SelectionFg
	if key.Fg.Kind == 0 {
		key = m.Theme.TitleOrForeground()
	}
	if baseBg.Kind == xui.ColorRGB && m.Theme.ToolName.Fg.Kind != 0 {
		key.Fg = m.Theme.ToolName.Fg
	}
	key.Bold = true
	label := m.Theme.TitleOrForeground()
	label.Bold = true
	if lightHelpBg(baseBg) {
		key.Fg = xui.IndexedColor(235)
		label.Fg = xui.IndexedColor(238)
	}

	x := w - 1 - helpWidth(m.Help[start:], compact, method)
	separator := withHelpBg(m.Theme.Muted, baseBg)
	separator.Dim = false
	for i, hint := range m.Help[start:] {
		bg := baseBg
		if i%2 == 1 {
			bg = altBg
		}
		separator.Bg = bg
		segment := []components.Span{{Text: " ", Style: withHelpBg(label, bg)}}
		if compact {
			segment = append(segment, components.Span{Text: hint.Key, Style: withHelpBg(key, bg)})
		} else {
			segment = append(segment,
				components.Span{Text: hint.Key, Style: withHelpBg(key, bg)},
				components.Span{Text: " " + hint.Action, Style: withHelpBg(label, bg)},
			)
		}
		segment = append(segment, components.Span{Text: " " + helpArrow, Style: separator})
		x += components.PaintSpans(s, x, y, segment, method)
	}
	fillRange(s, x, y, w-x, xui.Style{Bg: m.Styles.HelpBg})
}

func lightHelpBg(c xui.Color) bool {
	return c.Kind == xui.ColorRGB && int(c.R)*299+int(c.G)*587+int(c.B)*114 > 128000
}

func withHelpBg(st xui.Style, bg xui.Color) xui.Style {
	st.Bg = bg
	st.Dim = false
	return st
}

func helpWidth(hints []Hint, compact bool, method xui.WidthMethod) int {
	width := 0
	for _, hint := range hints {
		text := " " + hint.Key + " "
		if !compact {
			text = " " + hint.Key + " " + hint.Action + " "
		}
		width += xui.StringWidth(text+helpArrow, method)
	}
	return width
}

// paintSelection tints the selected range. SelStart/SelEnd are document
// coordinates (Y = line index, X = display column); they are mapped to screen
// rows here, so lines scrolled out of view simply do not paint. Interior rows
// run edge to edge, matching diffview's active-row convention.
func paintSelection(s *components.Surface, m Model, scroll, gutterW, bodyH int) {
	x0, y0, x1, y1 := components.NormalizeSelectionOrder(m.SelStart.X, m.SelStart.Y, m.SelEnd.X, m.SelEnd.Y)
	for y := 1; y < 1+bodyH && y < s.Size.Height-1; y++ {
		line := scroll + y - 1
		if line < y0 || line > y1 {
			continue
		}
		fx0 := 0
		if line == y0 {
			fx0 = gutterW + x0 - m.XScroll
		}
		fx1 := s.Size.Width - 1
		if line == y1 {
			fx1 = gutterW + x1 - m.XScroll
		}
		if fx1 < 0 || fx0 > s.Size.Width-1 {
			continue
		}
		components.ApplySelectionHighlight(s, fx0, y, fx1, y, m.Theme.SelectionBg)
	}
}

// paintCursor exposes the caret cell so the host can point the terminal cursor
// at it. A caret that is scrolled away, past the body, or past the last line is
// dropped: pointing the terminal cursor at a cell the user cannot see is worse
// than showing no cursor at all.
func paintCursor(s *components.Surface, m Model, w, scroll, gutterW, bodyH int) {
	if m.CursorLine < 0 || m.CursorLine >= len(m.Lines) {
		return
	}
	y := 1 + m.CursorLine - scroll
	x := gutterW + m.CursorCol - m.XScroll
	if y < 1 || y >= 1+bodyH || x < gutterW || x >= w {
		return
	}
	s.Cursor = &components.Point{X: x, Y: y}
}

func clampScroll(scroll, lines int) int {
	if scroll < 0 {
		return 0
	}
	if scroll > lines-1 {
		return max(lines-1, 0)
	}
	return scroll
}

func lineNumberWidth(count int) int {
	if count < 1 {
		return 1
	}
	return len(strconv.Itoa(count))
}

func fillRow(s *components.Surface, y, w int, st xui.Style) {
	fillRange(s, 0, y, w, st)
}

func fillRange(s *components.Surface, x, y, w int, st xui.Style) {
	bg := xui.Style{Bg: st.Bg, Fg: st.Fg}
	for i := range w {
		s.SetCell(x+i, y, xui.Cell{Char: " ", Width: 1, Style: bg})
	}
}

// SkipCols drops the first cols display columns, so the remainder lines up with
// the pane's left edge after a horizontal scroll. Wide glyphs count their real
// width; the cluster straddling the cut is kept whole, because half a wide glyph
// has nowhere to go.
func skipCols(spans []components.Span, cols int, method xui.WidthMethod) []components.Span {
	if cols <= 0 {
		return spans
	}
	skipped := 0
	// Once the cut lands inside a cluster we keep that cluster whole and stop
	// skipping; without this the spans after it would each lose their head and
	// characters would vanish from the middle of the line.
	cut := false
	out := make([]components.Span, 0, len(spans))
	for _, sp := range spans {
		if cut {
			out = append(out, sp)
			continue
		}
		rest := sp.Text
		for rest != "" {
			cluster, cw, next := xui.FirstGrapheme(rest, method)
			rest = next
			if cw < 1 {
				cw = 1
			}
			if skipped+cw <= cols {
				skipped += cw
				continue
			}
			out = append(out, components.Span{Text: cluster + rest, Style: sp.Style})
			rest = ""
			cut = true
		}
	}
	return out
}

// ClipSpans keeps the longest prefix of spans that fits in width columns. A
// trailing wide glyph that does not fit is dropped rather than replaced by the
// next span's text, so a clipping pane never shows a character that is not
// where it claims to be.
func clipSpans(spans []components.Span, width int, method xui.WidthMethod) []components.Span {
	if width <= 0 {
		return nil
	}
	var out []components.Span
	used := 0
	for _, sp := range spans {
		if used >= width {
			break
		}
		if sp.Text == "" {
			continue
		}
		text := components.TruncateToWidth(sp.Text, width-used, method)
		if text == "" {
			break
		}
		out = append(out, components.Span{Text: text, Style: sp.Style})
		used += xui.StringWidth(text, method)
	}
	return out
}
