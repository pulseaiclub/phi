package text

import (
	"strings"

	"github.com/pulseaiclub/xui"
)

// tableSepW is the display width of a table cell separator (" │ ", "─┼─").
const tableSepW = 3

// maxGraphemeWidth returns the display width of the widest grapheme cluster in
// s. A wrapped column can never go below this without clipping a glyph.
func maxGraphemeWidth(s string) int {
	w := 0
	for rest := s; rest != ""; {
		_, cw, next := xui.FirstGrapheme(rest, xui.WidthUnicode)
		w = max(w, max(cw, 1))
		rest = next
	}
	return w
}

// fitTableWidths narrows column widths so the whole table fits in width
// terminal columns, taking the widest columns down first. mins holds each
// column's floor — the widest grapheme in its cells — and no column is shrunk
// below it. width <= 0 means unbounded: the natural widths are unchanged.
func fitTableWidths(widths []int, width int, mins []int) []int {
	cols := len(widths)
	if width <= 0 || cols == 0 {
		return widths
	}
	floor := func(i int) int {
		if i < len(mins) {
			return max(mins[i], 1)
		}
		return 1
	}
	minTotal := 0
	for i := range cols {
		minTotal += floor(i)
	}
	// The caller stacks rows when even this does not fit, so the clamp only
	// keeps the floors plus a positive share per column here.
	avail := max(width-tableSepW*(cols-1), minTotal)
	out := make([]int, cols)
	copy(out, widths)
	for i := range out {
		out[i] = max(out[i], floor(i))
	}
	total := 0
	for _, w := range out {
		total += w
	}
	if total <= avail {
		return out
	}
	// Shrink the widest columns first; narrow columns keep their size and no
	// column goes below its floor. avail >= minTotal, so this terminates.
	for total > avail {
		widest := -1
		for i := range out {
			if out[i] > floor(i) && (widest == -1 || out[i] > out[widest]) {
				widest = i
			}
		}
		if widest == -1 {
			break
		}
		out[widest]--
		total--
	}
	return out
}

// wrapCellText breaks a table cell into physical lines no wider than width
// columns. Explicit line breaks are preserved and words longer than width are
// split between grapheme clusters.
func wrapCellText(text string, width int) []string {
	// Unbounded: keep every line verbatim, spacing and all.
	if width <= 0 {
		return strings.Split(text, "\n")
	}
	width = max(width, 1)
	var out []string
	for para := range strings.SplitSeq(text, "\n") {
		out = append(out, wrapCellPara(para, width)...)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func wrapCellPara(para string, width int) []string {
	// Nothing to wrap: keep the paragraph verbatim so runs of spaces inside a
	// cell survive, and so width <= 0 stays unbounded.
	if width <= 0 || xui.StringWidth(para, xui.WidthUnicode) <= width {
		return []string{para}
	}
	var lines []string
	var cur strings.Builder
	curW := 0
	flush := func() {
		lines = append(lines, cur.String())
		cur.Reset()
		curW = 0
	}
	for word := range strings.FieldsSeq(para) {
		wordW := xui.StringWidth(word, xui.WidthUnicode)
		gap := 0
		if curW > 0 {
			gap = 1
		}
		if curW+gap+wordW <= width {
			if gap > 0 {
				cur.WriteString(" ")
				curW++
			}
			cur.WriteString(word)
			curW += wordW
			continue
		}
		if curW > 0 {
			flush()
		}
		if wordW <= width {
			cur.WriteString(word)
			curW = wordW
			continue
		}
		chunks := splitByWidth(word, width)
		lines = append(lines, chunks[:len(chunks)-1]...)
		last := chunks[len(chunks)-1]
		cur.WriteString(last)
		curW = xui.StringWidth(last, xui.WidthUnicode)
	}
	if curW > 0 || len(lines) == 0 {
		flush()
	}
	return lines
}

// splitByWidth cuts one over-long word into chunks of at most width columns.
func splitByWidth(word string, width int) []string {
	var chunks []string
	var cur strings.Builder
	curW := 0
	for rest := word; rest != ""; {
		cluster, cw, next := xui.FirstGrapheme(rest, xui.WidthUnicode)
		cw = max(cw, 1)
		if curW+cw > width && curW > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteString(cluster)
		curW += cw
		rest = next
	}
	if cur.Len() > 0 {
		chunks = append(chunks, cur.String())
	}
	if len(chunks) == 0 {
		chunks = []string{""}
	}
	return chunks
}
