package diffview

import (
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/codeview"
	"github.com/pulseaiclub/phi/internal/components/layout"
	"github.com/pulseaiclub/phi/internal/util/codesearch"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

// VisKind is one painted viewport line.
type VisKind int

const (
	VisRow VisKind = iota
	VisNote
)

// Vis is one viewport line produced by the review pane.
type Vis struct {
	Kind   VisKind
	Doc    int
	Side   *diffreview.SideBySideRow // nil in unified view
	Active bool
	Note   string
}

// Model is everything the painter needs for one frame.
type Model struct {
	Theme       components.Theme
	Styles      Styles // zero value → ThemeStyles(Theme)
	Title       string
	Status      string
	Hint        string
	Shortcuts   []codeview.Hint // shared shortcut ribbon; takes precedence over Hint
	Rows        []diffreview.Row
	Vis         []Vis
	Scroll      int
	XScroll     int
	SideBySide  bool
	Help        bool
	Prompt      string // search or comment chrome; empty = status row
	PromptKind  string // "/" or "note" or ""
	CursorByte  int    // comment editor cursor
	Highlighted map[int][]components.Span
	Match       string // literal query to wash in the painted rows; "" = none
	MatchFold   bool   // wash q case-insensitively (smartcase folded the query)
	Empty       string
}

// Paint draws a full-screen diff review surface.
func Paint(ctx components.DrawContext, model Model) components.Surface {
	w, h := ctx.Max.Width, ctx.Max.Height
	if w < 1 {
		w = 80
	}
	if h < 1 {
		h = 24
	}
	s := components.NewSurface(w, h, nil)
	th := model.Theme
	if model.Styles.IsZero() {
		model.Styles = ThemeStyles(th)
	}
	method := ctx.Method

	fillRow(&s, 0, w, th.Title)
	title := model.Title
	if title == "" {
		title = "diff review"
	}
	s.Print(1, 0, components.TruncateToWidth(title, w-2, method), th.TitleOrForeground(), method)

	bodyH := max(h-2, 1)
	if len(model.Vis) == 0 && model.Empty != "" {
		s.Print(1, 2, components.TruncateToWidth(model.Empty, w-2, method), th.Muted, method)
	} else {
		y := 1
		for i := model.Scroll; i < len(model.Vis) && y < 1+bodyH; i++ {
			paintVis(&s, y, w, model, model.Vis[i], method)
			y++
		}
	}

	statusY := h - 1
	fillRow(&s, statusY, w, th.Muted)
	if model.PromptKind != "" {
		prefix := model.PromptKind + " "
		s.Print(0, statusY, prefix, th.ToolName, method)
		s.Print(
			len(prefix),
			statusY,
			components.TruncateToWidth(model.Prompt, w-len(prefix)-1, method),
			th.Foreground,
			method,
		)
		if model.PromptKind == "note" {
			col := len(prefix)
			rest := model.Prompt[:min(model.CursorByte, len(model.Prompt))]
			// Match Surface.Print, which gives line breaks a cell in the one-line preview.
			for rest != "" && col < w {
				_, width, next := xui.FirstGrapheme(rest, method)
				col += max(width, 1)
				rest = next
			}
			if col < w {
				s.Cursor = &components.Point{X: col, Y: statusY}
			}
		}
	} else if len(model.Shortcuts) > 0 {
		codeview.PaintStatus(&s, w, h, codeview.Model{
			Theme:  th,
			Status: model.Status,
			Help:   model.Shortcuts,
		}, method)
	} else {
		left := model.Status
		right := model.Hint
		if right == "" {
			right = "j/k move" + chrome.Sep + "s split" + chrome.Sep + "i note" + chrome.Sep + "a send" + chrome.Sep + "? help" + chrome.Sep + "q quit"
		}
		s.Print(1, statusY, components.TruncateToWidth(left, w/2, method), th.Muted, method)
		rw := xui.StringWidth(right, method)
		if rw < w-2 {
			s.Print(w-1-rw, statusY, right, th.Muted, method)
		}
	}

	if model.Help {
		paintHelp(&s, th, method)
	}
	return s
}

func paintVis(s *components.Surface, y, w int, model Model, v Vis, method xui.WidthMethod) {
	th := model.Theme
	switch v.Kind {
	case VisNote:
		st := th.Warning
		if v.Active {
			st.Bg = th.SelectionBg.Bg
		}
		fillRow(s, y, w, st)
		s.Print(2, y, components.TruncateToWidth("▸ "+v.Note, w-3, method), st, method)
	default:
		if model.SideBySide && v.Side != nil && v.Side.Full < 0 {
			paintSideRow(s, y, w, model, v, method)
			return
		}
		doc := v.Doc
		if doc < 0 || doc >= len(model.Rows) {
			return
		}
		paintDocRow(s, y, w, model, model.Rows[doc], doc, v.Active, method)
	}
}

func paintSideRow(s *components.Surface, y, w int, model Model, v Vis, method xui.WidthMethod) {
	mid := w / 2
	if mid < 8 {
		paintDocRow(s, y, w, model, model.Rows[v.Doc], v.Doc, v.Active, method)
		return
	}
	side := *v.Side
	paintSideCell(
		s,
		y,
		0,
		mid,
		model,
		side.Left,
		v.Active && (side.Left == v.Doc || side.Left < 0 && side.Right != v.Doc),
		true,
		method,
	)
	s.SetCell(mid, y, xui.Cell{Char: "│", Width: 1, Style: model.Theme.Border})
	paintSideCell(
		s,
		y,
		mid+1,
		w-(mid+1),
		model,
		side.Right,
		v.Active && (side.Right == v.Doc || side.Right < 0),
		false,
		method,
	)
}

func paintSideCell(
	s *components.Surface,
	y, x, width int,
	model Model,
	doc int,
	active bool,
	left bool,
	method xui.WidthMethod,
) {
	if width <= 0 {
		return
	}
	th := model.Theme
	if doc < 0 || doc >= len(model.Rows) {
		if active {
			fillRange(s, x, y, width, th.SelectionBg)
		}
		return
	}
	row := model.Rows[doc]
	gutter := diffreview.SideGutter(model.Rows, row, left)
	paintCoded(s, x, y, width, model, row, doc, gutter, active, method)
}

func paintDocRow(
	s *components.Surface,
	y, w int,
	model Model,
	row diffreview.Row,
	doc int,
	active bool,
	method xui.WidthMethod,
) {
	paintCoded(s, 0, y, w, model, row, doc, row.Gutter, active, method)
}

func paintCoded(
	s *components.Surface,
	x, y, width int,
	model Model,
	row diffreview.Row,
	doc int,
	gutter string,
	active bool,
	method xui.WidthMethod,
) {
	PaintRow(s, x, y, width, RowPaint{
		Row:         row,
		Gutter:      gutter,
		Styles:      model.Styles,
		Highlighted: model.Highlighted[doc],
		Active:      active,
		SelectionBg: model.Theme.SelectionBg.Bg,
		XScroll:     model.XScroll,
		Match:       model.Match,
		MatchFold:   model.MatchFold,
	}, method)
}

// RowPaint is everything PaintRow needs for one document row.
type RowPaint struct {
	Row    diffreview.Row
	Gutter string // the unified or side-by-side gutter; unused on header rows
	Styles Styles

	Highlighted []components.Span // syntax spans of the code; nil = the row color
	Active      bool              // selection wash under the row instead of its change tint
	SelectionBg xui.Color
	XScroll     int
	Match       string // literal search query to wash in this row; "" = none
	MatchFold   bool   // wash q case-insensitively
}

// PaintRow paints one document row across [x, x+width) of s: the gutter and
// the highlighted code — or the file / hunk header forms. The
// wash runs to the rect's right edge, so a caller insets the rect and the
// row reads as one bar.
func PaintRow(s *components.Surface, x, y, width int, p RowPaint, method xui.WidthMethod) {
	if width <= 0 {
		return
	}
	row, st := p.Row, p.Styles
	bg := st.RowBg(row.Kind)
	if p.Active {
		bg = p.SelectionBg
	}
	if bg.Kind != 0 {
		fillRange(s, x, y, width, xui.Style{Bg: bg})
	}
	switch row.Kind {
	case diffreview.RowFile:
		paintFileRow(s, x, y, width, p, bg, method)
	case diffreview.RowHunk:
		spans := washMatches([]components.Span{
			{Text: row.Prefix, Style: onBg(st.Hunk, bg)},
			{Text: row.Code, Style: onBg(st.HunkContext, bg)},
		}, p, st)
		paintSpans(s, x, y, width, spans, method)
	case diffreview.RowContext, diffreview.RowAdd, diffreview.RowDelete:
		paintCodeRow(s, x, y, width, p, bg, method)
	default:
		text := onBg(st.Row(row.Kind), bg)
		spans := washMatches([]components.Span{{Text: row.Text, Style: text}}, p, st)
		paintSpans(s, x, y, width, spans, method)
	}
}

// washMatches applies the live query's hits to the spans a row is about to
// paint. Ranges are byte offsets into the spans' concatenated text, which is
// exactly what the review pane feeds codesearch.Engine, so a washed hit is one
// the match set promised.
func washMatches(spans []components.Span, p RowPaint, st Styles) []components.Span {
	if p.Match == "" {
		return spans
	}
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	return codeview.ApplyMatches(spans, codesearch.Ranges(b.String(), p.Match, p.MatchFold), st.Search)
}

// paintCodeRow lays the gutter and the code of one hunk body row.
func paintCodeRow(s *components.Surface, x, y, width int, p RowPaint, bg xui.Color, method xui.WidthMethod) {
	row, st := p.Row, p.Styles
	gutterX := x
	gw := xui.StringWidth(p.Gutter, method)

	s.Print(gutterX, y, p.Gutter, st.Gutter(row.Kind, bg), method)
	codeW := width - (gutterX - x) - gw
	if codeW < 1 {
		return
	}
	spans := p.Highlighted
	if len(spans) == 0 {
		spans = []components.Span{{Text: row.Code, Style: onBg(st.Row(row.Kind), bg)}}
	} else {
		spans = withBg(spans, bg)
	}
	spans = applyInline(spans, row.Code, row.InlineSpans, st.InlineMark(row.Kind))
	// After the inline marks so a hit wash also wins on the word blocks.
	spans = washMatches(spans, p, st)
	if p.XScroll > 0 {
		spans = skipCols(spans, p.XScroll, method)
	}
	paintSpans(s, gutterX+gw, y, codeW, spans, method)
}

// paintFileRow is the file header: status letter, path, and the line totals
// right-aligned so a file list reads as a table.
func paintFileRow(
	s *components.Surface,
	x, y, width int,
	p RowPaint,
	bg xui.Color,
	method xui.WidthMethod,
) {
	row, st := p.Row, p.Styles
	head := washMatches([]components.Span{
		{Text: row.FileStatus.String() + "  ", Style: onBg(st.Status(row.FileStatus), bg)},
		{Text: row.Text, Style: onBg(st.File, bg)},
	}, p, st)
	totals := withBg(StatSpans(row.Stat, st), bg)
	totalsW := spansWidth(totals, method)
	if totalsW > 0 && width-totalsW-2 >= 8 {
		paintSpans(s, x, y, width-totalsW-2, head, method)
		paintSpans(s, x+width-totalsW-1, y, totalsW+1, totals, method)
		return
	}
	paintSpans(s, x, y, width, head, method)
}

func paintSpans(s *components.Surface, x, y, width int, spans []components.Span, method xui.WidthMethod) {
	components.PaintSpans(s, x, y, clipSpans(spans, width, method), method)
}

func spansWidth(spans []components.Span, method xui.WidthMethod) int {
	w := 0
	for _, sp := range spans {
		w += xui.StringWidth(sp.Text, method)
	}
	return w
}

// onBg puts a style on the row wash. A zero bg leaves the style alone, so
// palette themes keep the terminal's own background.
func onBg(st xui.Style, bg xui.Color) xui.Style {
	if bg.Kind != 0 {
		st.Bg = bg
	}
	return st
}

// withBg copies spans onto the row wash. The copy matters: highlighted spans
// are cached across frames and must not be mutated by one row's cursor.
func withBg(spans []components.Span, bg xui.Color) []components.Span {
	if bg.Kind == 0 {
		return spans
	}
	out := append([]components.Span(nil), spans...)
	for i := range out {
		out[i].Style.Bg = bg
	}
	return out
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

func skipCols(spans []components.Span, cols int, method xui.WidthMethod) []components.Span {
	if cols <= 0 {
		return spans
	}
	skipped := 0
	// Once the cut lands inside a cluster we keep that cluster whole and stop
	// skipping; otherwise every later span loses its head and characters
	// vanish from the middle of the line.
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
		text := components.TruncateToWidth(sp.Text, width-used, method)
		if text == "" {
			break
		}
		out = append(out, components.Span{Text: text, Style: sp.Style})
		used += xui.StringWidth(text, method)
	}
	return out
}

func paintHelp(s *components.Surface, th components.Theme, method xui.WidthMethod) {
	lines := []string{
		"j/k  move          ]c/[c  change     i  add/edit note",
		"J/K  file          ]n/[n  note       x  delete note",
		"s    side-by-side  /      search     a  send to agent",
		"f    find file     n/N    next hit   r  refresh",
		"gg/G top/bottom    y      copy line",
		"q/Esc close        ?      this help",
	}
	w := 0
	for _, l := range lines {
		w = max(w, xui.StringWidth(l, method))
	}
	boxW := min(s.Size.Width-4, w+4)
	boxH := min(s.Size.Height-2, len(lines)+2)
	ox := max(0, (s.Size.Width-boxW)/2)
	oy := max(0, (s.Size.Height-boxH)/2)
	panel := components.NewSurface(boxW, boxH, nil)
	fill := xui.Style{Fg: th.Foreground.Fg}
	for y := range boxH {
		fillRange(&panel, 0, y, boxW, fill)
	}
	layout.DrawRoundedBorder(&panel, layout.BorderRounded, chrome.ModalBorder(th),
		&layout.BorderLabel{Text: " diff review ", Style: chrome.PanelTitle(th)}, nil, nil, nil, method)
	for i, l := range lines {
		if i+1 >= boxH-1 {
			break
		}
		panel.Print(2, i+1, components.TruncateToWidth(l, boxW-4, method), th.Foreground, method)
	}
	s.Children = append(s.Children, components.SubSurface{
		Origin:  components.Point{X: ox, Y: oy},
		Z:       10,
		Surface: panel,
	})
}
