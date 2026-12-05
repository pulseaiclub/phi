package block

import (
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/diffview"
	"github.com/pulseaiclub/phi/internal/components/status"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

// DiffBlock renders an edit tool's result — the unified diff it wrote — as a
// diff rather than a dim text blob:
//
//	✓ edit  internal/tui/editor/editor.go  +2 -1  ▶
//
// The mapper opens edit rows expanded (rowOpensItself): the patch is the one
// thing worth reading. Enter or a click on the title collapses it to one
// title row that still carries the line totals; Enter again brings it back:
//
//	✓ edit  internal/tui/editor/editor.go  +2 -1  ▼
//	  ▎ M  internal/tui/editor/editor.go             +2 -1
//	   @@ -10,3 +10,4 @@ func NewEditor(
//	   ▎    import "fmt"
//	   ▎  - oldValue := 1
//	   ▎  + newValue := 2
//
// Output that does not parse as a diff (or an error result) falls back to the
// plain tool body, so a tool that merely shares the name still renders sanely.
type DiffBlock struct {
	Name     string
	Detail   string
	Output   string
	Error    string
	Status   status.ToolStatus
	Expanded bool
	Theme    components.Theme
	Spinner  *status.Spinner
	OnToggle func(expanded bool)

	titleH int
	cache  diffCache
}

// diffCache is the parsed form of Output, rebuilt only when Output or the
// palette changes — Draw runs every frame.
type diffCache struct {
	output string
	styles diffview.Styles
	plain  bool // Output is not a diff: render like ToolBlock
	rows   []diffreview.Row
	hl     map[int][]components.Span
	stat   diffreview.Stat
}

func (diffBlock *DiffBlock) theme() components.Theme {
	return themeOr(diffBlock.Theme)
}

func (diffBlock *DiffBlock) hasBody() bool {
	return strings.TrimSpace(diffBlock.Output) != "" || strings.TrimSpace(diffBlock.Error) != ""
}

// Handle toggles expansion on Enter/space. Mouse clicks arrive through ClickAt.
func (diffBlock *DiffBlock) Handle(ctx *components.EventContext, ev xui.Event) {
	if !diffBlock.hasBody() || !toggleKey(ev) {
		return
	}
	diffBlock.toggle()
	ctx.ConsumeAndRedraw()
}

// ClickAt toggles when the click lands on the title row; the diff body stays
// selectable for copy-on-select.
func (diffBlock *DiffBlock) ClickAt(_, y int) bool {
	if !diffBlock.hasBody() || !titleHit(diffBlock.titleH, y) {
		return false
	}
	diffBlock.toggle()
	return true
}

func (diffBlock *DiffBlock) toggle() {
	diffBlock.Expanded = !diffBlock.Expanded
	if diffBlock.OnToggle != nil {
		diffBlock.OnToggle(diffBlock.Expanded)
	}
}

// CopyText returns name, detail, and the raw patch — what a programmer pastes
// into `git apply`, never the painted rows.
func (diffBlock *DiffBlock) CopyText() string {
	var b strings.Builder
	b.WriteString(diffBlock.Name)
	if diffBlock.Detail != "" {
		b.WriteByte(' ')
		b.WriteString(diffBlock.Detail)
	}
	if out := strings.TrimSpace(diffBlock.Output); out != "" {
		b.WriteByte('\n')
		b.WriteString(out)
	}
	if err := strings.TrimSpace(diffBlock.Error); err != "" {
		b.WriteByte('\n')
		b.WriteString("Error: ")
		b.WriteString(err)
	}
	return b.String()
}

// build refreshes the parsed cache from Output and the theme.
func (diffBlock *DiffBlock) build(th components.Theme) {
	styles := diffview.ThemeStyles(th)
	if diffBlock.cache.output == diffBlock.Output && diffBlock.cache.styles == styles {
		return
	}
	cache := diffCache{output: diffBlock.Output, styles: styles}
	cache.plain = strings.TrimSpace(diffBlock.Output) == "" || strings.TrimSpace(diffBlock.Error) != ""
	if !cache.plain {
		cache.plain = !parseDiff(diffBlock.Output, &cache)
	}
	cache.hl = diffview.HighlightRows(cache.rows, styles)
	diffBlock.cache = cache
}

// parseDiff fills cache with the transcript layout of input — file headers,
// hunk headers, and body rows, no line numbers — and reports whether there
// was a diff to show.
func parseDiff(input string, cache *diffCache) bool {
	doc, err := diffreview.Parse(input)
	if err != nil {
		return false
	}
	rows := doc.RowsWithOptions(diffreview.RenderOptions{
		ShowFileHeaders:      true,
		ShowHunkHeaders:      true,
		ShowContext:          true,
		ShowNoNewlineMarkers: true,
	})
	code := false
	for _, row := range rows {
		switch row.Kind {
		case diffreview.RowContext, diffreview.RowAdd, diffreview.RowDelete:
			code = true
		case diffreview.RowFile:
			cache.stat.Adds += row.Stat.Adds
			cache.stat.Deletes += row.Stat.Deletes
		}
	}
	if !code {
		return false
	}
	cache.rows = rows
	return true
}

// Draw renders the title with the line totals and, expanded, the patch.
func (diffBlock *DiffBlock) Draw(ctx components.DrawContext) components.Surface {
	th := diffBlock.theme()
	w := ctx.Max.Width
	if w <= 0 {
		w = 40
	}
	diffBlock.build(th)

	titleLines := components.WrapSpans(diffBlock.titleSpans(th), w, ctx.Method)
	diffBlock.titleH = len(titleLines)

	const inset = 2
	bodyW := w - inset
	var plainLines []components.RichLine
	shown := diffBlock.cache.rows
	if !diffBlock.Expanded || !diffBlock.hasBody() {
		shown = nil
	} else if diffBlock.cache.plain {
		shown = nil
		plainLines = toolBodyLines(diffBlock.Error, diffBlock.Output, th, w, ctx.Method)
	}

	h := max(len(titleLines)+len(plainLines)+len(shown), 1)
	s := components.NewSurface(w, h, diffBlock)
	y := 0
	for _, line := range titleLines {
		components.PaintSpans(&s, 0, y, line, ctx.Method)
		y++
	}
	for _, line := range plainLines {
		components.PaintSpans(&s, inset, y, line, ctx.Method)
		y++
	}
	for i, row := range shown {
		diffview.PaintRow(&s, inset, y, bodyW, diffview.RowPaint{
			Row:         row,
			Gutter:      row.Gutter,
			Rail:        true,
			Styles:      diffBlock.cache.styles,
			Highlighted: diffBlock.cache.hl[i],
		}, ctx.Method)
		y++
	}
	return s
}

// titleSpans builds the "✓ edit path +N -M ▶" header; the totals are what a
// reviewer scans a transcript of edits by.
func (diffBlock *DiffBlock) titleSpans(th components.Theme) []components.Span {
	icon, iconSt := chrome.ToolIcon(diffBlock.Status, th, diffBlock.Spinner)
	spans := []components.Span{
		{Text: icon + " ", Style: iconSt},
		{Text: diffBlock.Name, Style: th.ToolName},
	}
	if diffBlock.Detail != "" {
		spans = append(spans, components.Span{Text: " " + diffBlock.Detail, Style: th.Muted})
	}
	if totals := diffview.StatSpans(diffBlock.cache.stat, diffBlock.cache.styles); len(totals) > 0 {
		spans = append(spans, components.Span{Text: "  "})
		spans = append(spans, totals...)
	}
	if suf := chrome.StatusSuffix(diffBlock.Status); suf != "" {
		spans = append(spans, components.Span{Text: suf, Style: th.Muted})
	}
	if diffBlock.hasBody() {
		spans = append(spans, components.Span{Text: chrome.ExpandArrow(diffBlock.Expanded), Style: th.Muted})
	}
	return spans
}

// themeOr is the block's palette, or the default for a zero Theme (tests,
// previews).
func themeOr(th components.Theme) components.Theme {
	if th.Success.Fg.Kind == 0 && th.Foreground.Fg.Kind == 0 {
		return components.DefaultTheme()
	}
	return th
}

// toolBodyLines wraps an expanded plain tool body — the error line, then the
// output dimmed — at the inset width of a block width w.
func toolBodyLines(errText, output string, th components.Theme, w int, method xui.WidthMethod) []components.RichLine {
	width := w
	if width > 2 {
		width -= 2
	}
	if width < 1 {
		width = 1
	}
	var lines []components.RichLine
	if err := strings.TrimSpace(errText); err != "" {
		lines = append(lines, components.WrapSpans([]components.Span{
			{Text: "Error: " + err, Style: th.Destructive},
		}, width, method)...)
	}
	if out := strings.TrimSpace(output); out != "" {
		fg := th.Foreground
		fg.Dim = true
		lines = append(lines, components.WrapSpans([]components.Span{
			{Text: out, Style: fg},
		}, width, method)...)
	}
	return lines
}
