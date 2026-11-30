package text

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/pulseaiclub/xui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	goldtext "github.com/yuin/goldmark/text"

	"github.com/pulseaiclub/phi/internal/components"
)

var rePathish = regexp.MustCompile(`\b[\w./-]+/(?:[\w./-]*/)?|\b[\w-]+\.(?:go|ts|js|md|json|zig)\b`)

var mdParser = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
).Parser()

// RenderMarkdown turns CommonMark/GFM into theme-colored spans for the TUI.
// Structural markers (#, `, *) are stripped; emphasis and block chrome are
// expressed via xui.Style and Theme semantic colors.
//
// width is the container width in terminal columns; tables are laid out to fit
// inside it (cells wrap instead of overrunning the border). width <= 0 means
// unbounded: tables keep their natural column widths.
func RenderMarkdown(src string, th components.Theme, width int) []components.Span {
	if src == "" {
		return nil
	}
	source := []byte(src)
	doc := mdParser.Parse(goldtext.NewReader(source))
	r := &mdRenderer{source: source, th: th, width: width}
	r.blockChildren(doc)
	if len(r.out) == 0 {
		return []components.Span{{Text: src, Style: th.Foreground}}
	}
	return r.out
}

type mdRenderer struct {
	source []byte
	th     components.Theme
	width  int
	out    []components.Span

	// inline stack
	bold, italic, strike, code bool
	link                       bool
	heading                    *xui.Style
}

func (r *mdRenderer) write(s string, st xui.Style) {
	if s == "" {
		return
	}
	r.out = append(r.out, components.Span{Text: s, Style: st})
}

func (r *mdRenderer) nl() {
	r.write("\n", r.th.Foreground)
}

func (r *mdRenderer) blankLine() {
	if len(r.out) == 0 {
		return
	}
	// Avoid stacking more than one blank line between blocks.
	txt := r.out[len(r.out)-1].Text
	if strings.HasSuffix(txt, "\n\n") {
		return
	}
	if strings.HasSuffix(txt, "\n") {
		r.write("\n", r.th.Foreground)
		return
	}
	r.write("\n\n", r.th.Foreground)
}

func (r *mdRenderer) inlineStyle() xui.Style {
	st := r.th.Foreground
	if r.heading != nil {
		st = *r.heading
	}
	switch {
	case r.code:
		st = r.th.ToolName
		if r.heading != nil {
			st.Bold = true
		}
	case r.link:
		st = r.th.Accent
	}
	if r.bold {
		st.Bold = true
	}
	if r.italic {
		st.Italic = true
	}
	if r.strike {
		st.Strikethrough = true
	}
	return st
}

func (r *mdRenderer) blockChildren(n ast.Node) {
	first := true
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if !first {
			switch c.Kind() {
			case ast.KindParagraph, ast.KindHeading, ast.KindFencedCodeBlock,
				ast.KindCodeBlock, ast.KindBlockquote, ast.KindList,
				ast.KindThematicBreak, east.KindTable:
				r.blankLine()
			}
		}
		first = false
		r.renderBlock(c)
	}
}

func (r *mdRenderer) renderBlock(n ast.Node) {
	switch n.Kind() {
	case ast.KindDocument:
		r.blockChildren(n)
	case ast.KindParagraph:
		r.renderInlineChildren(n)
	case ast.KindHeading:
		h := n.(*ast.Heading)
		r.renderHeading(h)
	case ast.KindBlockquote:
		r.renderBlockquote(n)
	case ast.KindList:
		r.renderList(n.(*ast.List))
	case ast.KindListItem:
		// Handled by renderList.
		r.renderListItem(n.(*ast.ListItem), "• ")
	case ast.KindTextBlock:
		r.renderInlineChildren(n)
	case ast.KindFencedCodeBlock:
		r.renderFencedCode(n.(*ast.FencedCodeBlock))
	case ast.KindCodeBlock:
		r.renderIndentedCode(n.(*ast.CodeBlock))
	case ast.KindThematicBreak:
		r.write("────────", r.th.Border)
	case east.KindTable:
		r.renderTable(n.(*east.Table))
	case east.KindTaskCheckBox:
		// Handled inside list item / inline.
	default:
		if n.HasChildren() {
			r.blockChildren(n)
		}
	}
}

func (r *mdRenderer) renderHeading(h *ast.Heading) {
	base := r.th.TitleOrForeground()
	if h.Level >= 4 {
		base = r.th.Muted
		base.Bold = true
		base.Dim = false
	}
	prev := r.heading
	r.heading = &base
	r.renderInlineChildren(h)
	r.heading = prev
}

func (r *mdRenderer) renderBlockquote(n ast.Node) {
	// Collect quote body, then prefix each visual line with a rule.
	sub := &mdRenderer{source: r.source, th: r.th, width: quoteBodyWidth(r.width)}
	sub.blockChildren(n)
	body := spansText(sub.out)
	lines := strings.Split(body, "\n")
	quote := r.th.Muted
	quote.Italic = true
	rule := r.th.Border
	prefix := "▎ "
	if r.width > 0 && r.width < 3 {
		// Not enough room for the two-column rule — not even for a bare bar
		// plus a wide glyph. Drop the prefix entirely below 3 columns.
		prefix = ""
	}
	for i, line := range lines {
		if i > 0 {
			r.nl()
		}
		r.write(prefix, rule)
		if line != "" {
			r.write(line, quote)
		}
	}
}

func (r *mdRenderer) renderList(list *ast.List) {
	i := 0
	for c := list.FirstChild(); c != nil; c = c.NextSibling() {
		item, ok := c.(*ast.ListItem)
		if !ok {
			continue
		}
		if i > 0 {
			r.nl()
		}
		marker := "• "
		if list.IsOrdered() {
			num := list.Start + i
			marker = fmt.Sprintf("%d. ", num)
		}
		r.renderListItem(item, marker)
		i++
	}
}

func (r *mdRenderer) renderListItem(item *ast.ListItem, marker string) {
	r.write(marker, r.th.Muted)

	// Task checkbox as first child of paragraph.
	if p := item.FirstChild(); p != nil {
		if tb := firstTaskBox(p); tb != nil {
			if tb.IsChecked {
				r.write("☑ ", r.th.Success)
			} else {
				r.write("☐ ", r.th.Muted)
			}
		}
	}

	// Render item body; indent continuation lines conceptually via soft wrap
	// (caller wraps spans). Nested lists get a newline + indent.
	first := true
	for c := item.FirstChild(); c != nil; c = c.NextSibling() {
		if !first {
			r.nl()
			r.write("  ", r.th.Foreground)
		}
		first = false
		switch c.Kind() {
		case ast.KindList:
			r.renderList(c.(*ast.List))
		case ast.KindParagraph, ast.KindTextBlock:
			r.renderInlineChildren(c)
		case east.KindTable:
			r.renderNestedTable(c.(*east.Table))
		default:
			r.renderBlock(c)
		}
	}
}

func firstTaskBox(n ast.Node) *east.TaskCheckBox {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if tb, ok := c.(*east.TaskCheckBox); ok {
			return tb
		}
	}
	return nil
}

func (r *mdRenderer) renderFencedCode(n *ast.FencedCodeBlock) {
	lang := ""
	if n.Info != nil {
		lang = strings.TrimSpace(string(n.Info.Segment.Value(r.source)))
		if i := strings.IndexAny(lang, " \t"); i >= 0 {
			lang = lang[:i]
		}
	}
	code := codeBlockString(n, r.source)
	r.renderCodeBlock(code, lang)
}

func (r *mdRenderer) renderIndentedCode(n *ast.CodeBlock) {
	r.renderCodeBlock(codeBlockString(n, r.source), "")
}

func (r *mdRenderer) renderCodeBlock(code, lang string) {
	code = strings.TrimRight(code, "\n")
	// Language caption only — no box or rule chrome (those get copied with the code).
	if lang != "" {
		r.write(lang, r.th.Muted)
		r.nl()
	}
	lines := highlightCodeLines(code, lang, r.th)
	if len(lines) == 0 {
		lines = [][]components.Span{{}}
	}
	for i, line := range lines {
		if i > 0 {
			r.nl()
		}
		r.out = append(r.out, line...)
	}
}

// highlightCodeLines syntax-highlights a code block, returning one span slice per line.
func highlightCodeLines(code, lang string, th components.Theme) [][]components.Span {
	if code == "" {
		return [][]components.Span{{}}
	}
	fallback := func() [][]components.Span {
		raw := strings.Split(code, "\n")
		out := make([][]components.Span, len(raw))
		for i, line := range raw {
			if line == "" {
				out[i] = nil
				continue
			}
			out[i] = []components.Span{{Text: line, Style: th.ToolName}}
		}
		return out
	}
	if lang == "" {
		return fallback()
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		lexer = lexers.Analyse(code)
	}
	if lexer == nil {
		return fallback()
	}
	lexer = chroma.Coalesce(lexer)
	it, err := lexer.Tokenise(nil, code)
	if err != nil {
		return fallback()
	}
	var lines [][]components.Span
	var cur []components.Span
	flush := func() {
		lines = append(lines, cur)
		cur = nil
	}
	for _, tok := range it.Tokens() {
		st := chromaStyle(tok.Type, th)
		parts := strings.Split(tok.Value, "\n")
		for i, part := range parts {
			if i > 0 {
				flush()
			}
			if part != "" {
				cur = append(cur, components.Span{Text: part, Style: st})
			}
		}
	}
	flush()
	// Token stream often ends with a trailing empty line after final \n.
	if len(lines) > 1 && len(lines[len(lines)-1]) == 0 && strings.HasSuffix(code, "\n") {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return fallback()
	}
	return lines
}

func chromaStyle(t chroma.TokenType, th components.Theme) xui.Style {
	switch {
	case t.InCategory(chroma.Comment), t.InCategory(chroma.CommentPreproc):
		return th.Muted
	case t.InCategory(chroma.Keyword), t.InCategory(chroma.KeywordType):
		st := th.ToolName
		st.Bold = true
		return st
	case t.InCategory(chroma.String), t.InCategory(chroma.LiteralString):
		return th.Success
	case t.InCategory(chroma.LiteralNumber), t.InCategory(chroma.LiteralDate):
		return th.Identity
	case t.InCategory(chroma.NameFunction), t.InCategory(chroma.NameClass):
		st := th.Accent
		st.Underline = false
		return st
	case t.InCategory(chroma.NameBuiltin), t.InCategory(chroma.NameDecorator):
		return th.TitleOrForeground()
	case t.InCategory(chroma.Operator), t.InCategory(chroma.Punctuation):
		return th.Foreground
	case t.InCategory(chroma.Error):
		return th.Destructive
	default:
		return th.Foreground
	}
}

func codeBlockString(n ast.Node, source []byte) string {
	var b strings.Builder
	for i := 0; i < n.Lines().Len(); i++ {
		line := n.Lines().At(i)
		b.Write(line.Value(source))
	}
	return b.String()
}

func (r *mdRenderer) renderTable(t *east.Table) {
	var rows [][]string
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		var cells []string
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			sub := &mdRenderer{source: r.source, th: r.th}
			sub.renderInlineChildren(cell)
			cells = append(cells, strings.TrimSpace(spansText(sub.out)))
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	}
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	widths := make([]int, cols)
	mins := make([]int, cols)
	for _, row := range rows {
		for i, c := range row {
			if w := xui.StringWidth(c, xui.WidthUnicode); w > widths[i] {
				widths[i] = w
			}
			// A column cannot go below its widest grapheme: wrapping cannot
			// split inside a glyph, so a narrower floor would clip it.
			if w := maxGraphemeWidth(c); w > mins[i] {
				mins[i] = w
			}
		}
	}
	// The horizontal grid needs every column at its grapheme floor plus the
	// separators; below that the columns would overflow no matter how the
	// widths are assigned, so stack the rows instead.
	if r.width > 0 && sumFloors(mins)+tableSepW*(cols-1) > r.width {
		r.renderStackedTable(rows, cols)
		return
	}
	// Fit the table inside the container: narrow the widest columns and wrap
	// their cell text, so no row ever exceeds r.width.
	widths = fitTableWidths(widths, r.width, mins)
	for ri, row := range rows {
		if ri > 0 {
			r.nl()
		}
		wrapped := make([][]string, cols)
		height := 1
		for i := 0; i < cols; i++ {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			wrapped[i] = wrapCellText(cell, widths[i])
			height = max(height, len(wrapped[i]))
		}
		for ln := 0; ln < height; ln++ {
			if ln > 0 {
				r.nl()
			}
			for i := 0; i < cols; i++ {
				cell := ""
				if ln < len(wrapped[i]) {
					cell = wrapped[i][ln]
				}
				pad := widths[i] - xui.StringWidth(cell, xui.WidthUnicode)
				pad = max(pad, 0)
				st := r.th.Foreground
				if ri == 0 {
					st.Bold = true
					st.Fg = r.th.ToolName.Fg
				}
				if i > 0 {
					r.write(" │ ", r.th.Border)
				}
				r.write(cell+strings.Repeat(" ", pad), st)
			}
		}
		if ri == 0 {
			r.nl()
			for i := 0; i < cols; i++ {
				if i > 0 {
					r.write("─┼─", r.th.Border)
				}
				r.write(strings.Repeat("─", widths[i]), r.th.Border)
			}
		}
	}
}

func (r *mdRenderer) renderInlineChildren(n ast.Node) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		r.renderInline(c)
	}
}

func (r *mdRenderer) renderInline(n ast.Node) {
	switch n.Kind() {
	case ast.KindText:
		t := n.(*ast.Text)
		seg := string(t.Segment.Value(r.source))
		if r.code || r.link {
			r.write(seg, r.inlineStyle())
		} else {
			r.out = append(r.out, highlightPathsStyled(seg, r.inlineStyle(), r.th)...)
		}
		// Chat UX: treat soft breaks as hard newlines so model output like
		// "a\nb" keeps its line structure instead of collapsing to a space.
		if t.SoftLineBreak() || t.HardLineBreak() {
			r.nl()
		}
	case ast.KindString:
		s := n.(*ast.String)
		r.write(string(s.Value), r.inlineStyle())
	case ast.KindCodeSpan:
		prev := r.code
		r.code = true
		r.renderInlineChildren(n)
		r.code = prev
	case ast.KindEmphasis:
		em := n.(*ast.Emphasis)
		if em.Level >= 2 {
			prev := r.bold
			r.bold = true
			r.renderInlineChildren(n)
			r.bold = prev
		} else {
			prev := r.italic
			r.italic = true
			r.renderInlineChildren(n)
			r.italic = prev
		}
	case east.KindStrikethrough:
		prev := r.strike
		r.strike = true
		r.renderInlineChildren(n)
		r.strike = prev
	case ast.KindLink:
		prev := r.link
		r.link = true
		r.renderInlineChildren(n)
		r.link = prev
	case ast.KindAutoLink:
		al := n.(*ast.AutoLink)
		prev := r.link
		r.link = true
		r.write(string(al.Label(r.source)), r.inlineStyle())
		r.link = prev
	case ast.KindImage:
		img := n.(*ast.Image)
		r.write("🖼 ", r.th.Muted)
		prev := r.link
		r.link = true
		r.renderInlineChildren(img)
		r.link = prev
	case east.KindTaskCheckBox:
		// Already rendered at list-item level.
	case ast.KindRawHTML:
		// Skip HTML for TUI safety.
	default:
		if n.HasChildren() {
			r.renderInlineChildren(n)
		}
	}
}

// highlightPathsStyled path-highlights plain text while preserving a base style
// (bold/italic/etc.) on non-path runs.
func highlightPathsStyled(text string, base xui.Style, th components.Theme) []components.Span {
	var out []components.Span
	last := 0
	for _, m := range rePathish.FindAllStringIndex(text, -1) {
		tok := text[m[0]:m[1]]
		if !looksHighlightable(tok) {
			continue
		}
		if m[0] > last {
			out = append(out, components.Span{Text: text[last:m[0]], Style: base})
		}
		pathSt := th.ToolName
		pathSt.Bold = base.Bold
		pathSt.Italic = base.Italic
		pathSt.Strikethrough = base.Strikethrough
		out = append(out, components.Span{Text: tok, Style: pathSt})
		last = m[1]
	}
	if last < len(text) {
		out = append(out, components.Span{Text: text[last:], Style: base})
	}
	if len(out) == 0 && text != "" {
		out = []components.Span{{Text: text, Style: base}}
	}
	return out
}

func looksHighlightable(s string) bool {
	if strings.Contains(s, "/") {
		return true
	}
	if strings.Contains(s, ".") {
		return true
	}
	return false
}

// renderNestedTable renders a table that sits inside a list item. Its rows
// start after the "• " marker and the 2-column continuation indent, so the
// table gets that much less room.
func (r *mdRenderer) renderNestedTable(n *east.Table) {
	if r.width <= 0 {
		r.renderTable(n)
		return
	}
	sub := &mdRenderer{source: r.source, th: r.th, width: indentBodyWidth(r.width)}
	sub.renderTable(n)
	r.out = append(r.out, sub.out...)
}

// renderStackedTable renders a table one row at a time, as "header: value"
// pairs wrapped to r.width. It is the fallback for containers too narrow for
// the horizontal grid, where cells and separators alone would not fit.
func (r *mdRenderer) renderStackedTable(rows [][]string, cols int) {
	header := rows[0]
	var lines []string
	if len(rows) == 1 {
		// Header-only table: no body rows to pair the headers with, so emit
		// them on their own instead of dropping the whole table.
		for i := range cols {
			if i >= len(header) {
				break
			}
			if h := strings.TrimSpace(header[i]); h != "" {
				lines = append(lines, wrapCellText(h, r.width)...)
			}
		}
	}
	for ri, row := range rows[1:] {
		if ri > 0 {
			lines = append(lines, "") // blank line between stacked rows
		}
		for i := range cols {
			value := ""
			if i < len(row) {
				value = strings.TrimSpace(row[i])
			}
			label := ""
			if i < len(header) {
				label = strings.TrimSpace(header[i])
			}
			switch {
			case label != "" && value != "":
				value = label + ": " + value
			case value == "":
				if label == "" {
					continue
				}
				value = label + ":"
			}
			lines = append(lines, wrapCellText(value, r.width)...)
		}
	}
	for i, line := range lines {
		if i > 0 {
			r.nl()
		}
		r.write(line, r.th.Foreground)
	}
}

// indentBodyWidth shrinks width by a 2-column block prefix — the "▎ " blockquote
// rule or the list marker plus its continuation indent — keeping at least one
// usable column. width <= 0 stays unbounded.
func indentBodyWidth(width int) int {
	if width <= 0 {
		return 0
	}
	return max(width-2, 1)
}

// quoteBodyWidth is indentBodyWidth for blockquotes: below 3 columns the
// two-column "▎ " rule would overflow, so the prefix shrinks with the width.
func quoteBodyWidth(width int) int {
	if width > 0 && width < 3 {
		return max(width-1, 1)
	}
	return indentBodyWidth(width)
}

// sumFloors adds the elements of xs, treating each as at least one column —
// the narrowest a column can be without clipping a glyph.
func sumFloors(xs []int) int {
	total := 0
	for _, x := range xs {
		total += max(x, 1)
	}
	return total
}

func spansText(spans []components.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}
