// Package diagram turns Mermaid source into terminal art. It is the one
// place that imports the renderer, so every viewer shares one width policy,
// theme mapping and definition of "drawable".
package diagram

import (
	"strings"

	"github.com/pulseaiclub/termaidgo"
	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
)

// Supported lists the Mermaid diagram types the renderer draws, in the order
// the picker's error copy names them.
var Supported = []string{
	"flowchart", "sequenceDiagram", "classDiagram", "erDiagram",
	"stateDiagram", "mindmap", "treeView", "gitGraph", "architecture",
	"block", "timeline", "gantt", "pie", "xychart", "quadrantChart",
	"journey", "kanban", "treemap", "packet",
}

// Paint draws src within width columns. It keeps the styled drawing when the
// default spacing already fits and otherwise falls back to the plain
// width-fitted drawing. The renderer cannot draw below 8 columns, so smaller
// requests are treated as 8 and may come back wider than asked; a caller
// narrower than that must pan or cut. ok is false when
// src names no drawable diagram, which is how a bad file reaches the viewer
// as a problem instead of as an empty block. clipped is true when even the
// fitted drawing was wider than width and its right edge was cut off.
func Paint(
	src string,
	width int,
	th components.Theme,
	method xui.WidthMethod,
) (lines []components.RichLine, ok, clipped bool) {
	return paint(src, width, th, method)
}

// PaintNatural draws src with the default spacing, however wide it comes
// out: the drawing for a viewer that scrolls sideways instead of shrinking.
func PaintNatural(src string, th components.Theme) ([]components.RichLine, bool) {
	lines := styled(src, th)
	if len(lines) == 0 {
		return nil, false
	}
	return trimBlankEdges(lines), true
}

func paint(src string, width int, th components.Theme, method xui.WidthMethod) ([]components.RichLine, bool, bool) {
	width = max(width, 8)
	if lines := styled(src, th); len(lines) > 0 {
		lines = trimBlankEdges(lines)
		if maxLineWidth(lines, method) <= width {
			return lines, true, false
		}
	}
	return paintPlain(termaidgo.FitToWidth(src, width), width, th, method)
}

// styled renders src with default spacing and maps the chunks onto th.
func styled(src string, th components.Theme) []components.RichLine {
	doc := termaidgo.RenderStyled(src)
	if doc == nil {
		return nil
	}
	st := ThemeStyles(th)
	lines := make([]components.RichLine, len(doc.Lines))
	for i, line := range doc.Lines {
		rl := make(components.RichLine, 0, len(line))
		for _, chunk := range line {
			rl = append(rl, components.Span{Text: chunk.Text, Style: st.For(chunk.Style)})
		}
		lines[i] = trimLine(rl)
	}
	return lines
}

func paintPlain(
	text string,
	width int,
	th components.Theme,
	method xui.WidthMethod,
) ([]components.RichLine, bool, bool) {
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil, false, false
	}
	raw := strings.Split(text, "\n")
	lines := make([]components.RichLine, len(raw))
	clipped := false
	for i, line := range raw {
		line = strings.TrimRight(line, " ")
		clipped = clipped || xui.StringWidth(line, method) > width
		lines[i] = components.RichLine{{Text: components.TruncateToWidth(line, width, method), Style: th.Foreground}}
	}
	return trimBlankEdges(lines), true, clipped
}

// trimLine drops trailing blank chunks and trailing spaces of a styled line.
// The canvas pads rows to the drawing's width; keeping the pads would make
// every row as wide as the widest one in selection copies.
func trimLine(rl components.RichLine) components.RichLine {
	for len(rl) > 0 {
		last := &rl[len(rl)-1]
		last.Text = strings.TrimRight(last.Text, " ")
		if last.Text != "" {
			break
		}
		rl = rl[:len(rl)-1]
	}
	return rl
}

// trimBlankEdges drops the all-blank rows the layouter pads above and below
// a drawing: in a transcript or a markdown block each is a wasted row.
func trimBlankEdges(lines []components.RichLine) []components.RichLine {
	blank := func(line components.RichLine) bool {
		for _, sp := range line {
			if strings.TrimSpace(sp.Text) != "" {
				return false
			}
		}
		return true
	}
	start, end := 0, len(lines)
	for start < end && blank(lines[start]) {
		start++
	}
	for end > start && blank(lines[end-1]) {
		end--
	}
	return lines[start:end]
}

func maxLineWidth(lines []components.RichLine, method xui.WidthMethod) int {
	w := 0
	for _, line := range lines {
		var b strings.Builder
		for _, sp := range line {
			b.WriteString(sp.Text)
		}
		w = max(w, xui.StringWidth(b.String(), method))
	}
	return w
}

// Kind returns the diagram type keyword of src ("flowchart", "sequenceDiagram",
// …), or "" when the first diagram line names none.
func Kind(src string) string {
	for line := range strings.Lines(src) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "%%") || strings.HasPrefix(line, "---") {
			continue
		}
		keyword, _, _ := strings.Cut(line, " ")
		if r := []rune(keyword); len(r) == 0 || !isLetter(r[0]) {
			continue
		}
		return keyword
	}
	return ""
}

func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// Problem says why src cannot be drawn, for the status row to act on. An
// unknown type gets the renderer's own sentence plus the supported list; a
// source that names a type but produces nothing gets a syntax hint.
func Problem(src string) string {
	if p := termaidgo.TypeProblem(src); p != "" {
		return p + " Supported types: " + strings.Join(Supported, ", ") + "."
	}
	return "the diagram rendered empty; check the Mermaid syntax (unbalanced brackets or quotes in the source are the usual cause)"
}
