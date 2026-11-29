package text

import (
	"strconv"
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
)

// cyrillicTable intentionally has long cells: at narrow widths they must wrap
// inside the columns instead of pushing the table past the container edge.
const cyrillicTable = `| Компонент | Ответственный | Описание |
| --- | --- | --- |
| рендеринг Markdown в ANSI | команда платформы | таблицы должны укладываться в ширину контейнера |
| кэш раскладки транскрипта | интерфейсное направление | перенос выполняется по словам внутри ячеек |
| оченьдлинноесловобезпробеловкотороенужнорезать | тестирование | проверка разрыва слов по графемным кластерам |
`

func TestRenderMarkdown_TableFitsWidth(t *testing.T) {
	th := components.DefaultTheme()

	for _, width := range []int{80, 90, 105} {
		t.Run("width="+strconv.Itoa(width), func(t *testing.T) {
			lines := strings.Split(spansText(RenderMarkdown(cyrillicTable, th, width)), "\n")

			for i, line := range lines {
				got := xui.StringWidth(line, xui.WidthUnicode)
				require.LessOrEqualf(t, got, width, "line %d wider than container: %q (%d > %d)", i, line, got, width)
			}

			// Every table line must be exactly as wide as its neighbors, so the
			// column borders line up across wrapped rows and the header rule.
			var tableLines []string
			for _, line := range lines {
				if strings.ContainsAny(line, "│─") {
					tableLines = append(tableLines, line)
				}
			}
			require.Greater(t, len(tableLines), 3, "expected a rendered table")
			want := xui.StringWidth(tableLines[0], xui.WidthUnicode)
			for _, line := range tableLines {
				assert.Equalf(t, want, xui.StringWidth(line, xui.WidthUnicode), "ragged table row: %q", line)
			}

			// Wrapping must not drop content: every word of the source is present.
			flat := strings.Join(lines, " ")
			for _, word := range []string{"рендеринг", "контейнера", "графемным", "кластерам"} {
				assert.Contains(t, flat, word)
			}
		})
	}
}

// nestedTable is cyrillicTable indented so it belongs to a list item.
var nestedTable = "- " + strings.ReplaceAll(strings.TrimRight(cyrillicTable, "\n"), "\n", "\n  ") + "\n"

func TestRenderMarkdown_TableInListItemFitsWidth(t *testing.T) {
	th := components.DefaultTheme()

	for _, width := range []int{80, 90, 105} {
		t.Run("width="+strconv.Itoa(width), func(t *testing.T) {
			lines := strings.Split(spansText(RenderMarkdown(nestedTable, th, width)), "\n")

			// Rows start after the "• " marker, so the whole line — marker
			// included — must still fit.
			tableLines := 0
			for i, line := range lines {
				got := xui.StringWidth(line, xui.WidthUnicode)
				require.LessOrEqualf(t, got, width, "line %d wider than container: %q (%d > %d)", i, line, got, width)
				if strings.ContainsAny(line, "│─") {
					tableLines++
				}
			}
			require.Greater(t, tableLines, 3, "expected a rendered table")
		})
	}
}

func TestRenderMarkdown_TableUnboundedWidth(t *testing.T) {
	th := components.DefaultTheme()
	// width <= 0 keeps the natural layout, even if it overflows a terminal.
	lines := strings.Split(spansText(RenderMarkdown(cyrillicTable, th, 0)), "\n")
	wide := 0
	for _, line := range lines {
		wide = max(wide, xui.StringWidth(line, xui.WidthUnicode))
	}
	assert.Greater(t, wide, 105)
}

func TestFitTableWidths(t *testing.T) {
	assert.Equal(t, []int{10, 20}, fitTableWidths([]int{10, 20}, 0), "unbounded keeps natural widths")
	assert.Equal(t, []int{10, 20}, fitTableWidths([]int{10, 20}, 100), "fits: untouched")

	got := fitTableWidths([]int{60, 30, 10}, 80)
	total := 0
	for _, w := range got {
		total += w
		assert.Positive(t, w)
	}
	assert.LessOrEqual(t, total+3*(len(got)-1), 80)
	assert.Equal(t, 10, got[2], "narrow column keeps its width")
	assert.Greater(t, got[0], got[1], "widest column keeps the surplus")
}

func TestWrapCellText(t *testing.T) {
	assert.Equal(t, []string{"альфа бета"}, wrapCellText("альфа бета", 20))
	assert.Equal(t, []string{"альфа", "бета"}, wrapCellText("альфа бета", 9))
	assert.Equal(t, []string{"a", "b"}, wrapCellText("a\nb", 10))
	// Long word is split between grapheme clusters, never past width.
	for _, line := range wrapCellText("оченьдлинноеслово", 6) {
		assert.LessOrEqual(t, xui.StringWidth(line, xui.WidthUnicode), 6)
	}
}

func TestWrapCellText_KeepsSpacing(t *testing.T) {
	// A cell that already fits is kept verbatim, so runs of spaces (inline code
	// such as `a  b`) are not collapsed.
	assert.Equal(t, []string{"a  b"}, wrapCellText("a  b", 10))
	assert.Equal(t, []string{"a  b"}, wrapCellText("a  b", 4))
	assert.Equal(t, []string{"a  b"}, wrapCellText("a  b", 0), "width <= 0 stays unbounded")
}
