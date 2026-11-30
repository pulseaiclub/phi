package text

import (
	"sort"
	"strings"

	"github.com/pulseaiclub/xui"
)

// tableSepW is the display width of a table cell separator (" │ ", "─┼─").
const tableSepW = 3

// minTableWidth is the narrowest a horizontal grid can get: one column per
// cell plus a separator between them. Below it the caller stacks the rows.
func minTableWidth(cols int) int {
	if cols <= 0 {
		return 0
	}
	return cols + tableSepW*(cols-1)
}

// fitTableWidths narrows column widths so the whole table fits in width
// terminal columns, taking the widest columns down first (water-filling).
// width <= 0 means unbounded: the natural widths are returned unchanged.
func fitTableWidths(widths []int, width int) []int {
	cols := len(widths)
	if width <= 0 || cols == 0 {
		return widths
	}
	// The caller stacks rows when even this does not fit, so the clamp only
	// keeps a positive share per column here.
	avail := max(width-tableSepW*(cols-1), cols)
	out := make([]int, cols)
	copy(out, widths)
	total := 0
	for _, w := range widths {
		total += w
	}
	if total <= avail {
		return out
	}
	// Shrink short columns last: walk columns shortest-first, capping the rest
	// at a common share of the remaining space.
	order := make([]int, cols)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return out[order[a]] < out[order[b]] })
	remaining := avail
	for k := range cols {
		i := order[k]
		share := max(remaining/(cols-k), 1)
		if out[i] <= share {
			remaining -= out[i]
			continue
		}
		left := remaining - share*(cols-k)
		for _, j := range order[k:] {
			out[j] = share
		}
		// Hand leftover columns to the widest columns so the table stays full.
		for n := cols - 1; n >= k && left > 0; n-- {
			out[order[n]]++
			left--
		}
		break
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
