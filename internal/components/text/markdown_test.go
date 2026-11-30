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

func TestRenderMarkdown_Basics(t *testing.T) {
	th := components.DefaultTheme()

	tests := []struct {
		name         string
		src          string
		wantContains []string
		wantAbsent   []string
		check        func(t *testing.T, spans []components.Span)
	}{
		{
			name:         "strips heading marker",
			src:          "# Hello",
			wantContains: []string{"Hello"},
			wantAbsent:   []string{"#"},
			check: func(t *testing.T, spans []components.Span) {
				require.NotEmpty(t, spans)
				assert.True(t, spans[0].Style.Bold)
				assert.Equal(t, th.Title.Fg, spans[0].Style.Fg)
			},
		},
		{
			name:         "inline code strips backticks",
			src:          "run `go test` now",
			wantContains: []string{"run ", "go test", " now"},
			wantAbsent:   []string{"`"},
			check: func(t *testing.T, spans []components.Span) {
				found := false
				for _, s := range spans {
					if s.Text == "go test" {
						found = true
						assert.True(t, s.Style.Equal(th.ToolName))
					}
				}
				assert.True(t, found, "expected toolName-styled code span")
			},
		},
		{
			name:         "emphasis",
			src:          "say **bold** and *italic*",
			wantContains: []string{"bold", "italic"},
			wantAbsent:   []string{"*", "**"},
			check: func(t *testing.T, spans []components.Span) {
				var sawBold, sawItalic bool
				for _, s := range spans {
					if s.Text == "bold" && s.Style.Bold {
						sawBold = true
					}
					if s.Text == "italic" && s.Style.Italic {
						sawItalic = true
					}
				}
				assert.True(t, sawBold && sawItalic)
			},
		},
		{
			name:         "unordered list bullets",
			src:          "- alpha\n- beta",
			wantContains: []string{"• ", "alpha", "beta"},
			wantAbsent:   []string{"- alpha"},
		},
		{
			name:         "fenced code omits language caption",
			src:          "```go\nfmt.Println(1)\n```",
			wantContains: []string{"fmt.Println"},
			wantAbsent:   []string{"go", "```", "│ ", "╭", "╰", "-----"},
		},
		{
			name:         "preserves soft newlines",
			src:          "line one\nline two",
			wantContains: []string{"line one\nline two"},
		},
		{
			name:         "link accent",
			src:          "see [docs](https://example.com)",
			wantContains: []string{"docs"},
			wantAbsent:   []string{"https://example.com", "[", "]"},
			check: func(t *testing.T, spans []components.Span) {
				for _, s := range spans {
					if s.Text == "docs" {
						assert.Equal(t, th.Accent.Fg, s.Style.Fg)
						return
					}
				}
				require.Fail(t, "docs span not found")
			},
		},
		{
			name:         "blockquote rule",
			src:          "> quoted",
			wantContains: []string{"▎ ", "quoted"},
			wantAbsent:   []string{">"},
		},
		{
			name:         "path highlight in prose",
			src:          "open internal/components/block.go please",
			wantContains: []string{"internal/components/block.go"},
			check: func(t *testing.T, spans []components.Span) {
				for _, s := range spans {
					if strings.Contains(s.Text, "internal/") {
						assert.True(t, s.Style.Equal(th.ToolName), "path style")
						return
					}
				}
				require.Fail(t, "path span not found")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spans := RenderMarkdown(tt.src, th, 0)
			got := spansText(spans)
			for _, w := range tt.wantContains {
				assert.Contains(t, got, w)
			}
			for _, a := range tt.wantAbsent {
				assert.NotContains(t, got, a)
			}
			if tt.check != nil {
				tt.check(t, spans)
			}
		})
	}
}

func TestRenderMarkdown_Empty(t *testing.T) {
	assert.Nil(t, RenderMarkdown("", components.DefaultTheme(), 0))
}

// markdownTable has long cells on purpose: at narrow widths they must wrap
// inside the columns instead of pushing the table past the container edge.
const markdownTable = `| Component | Owner | Description |
| --- | --- | --- |
| markdown rendering to ANSI | platform team | tables must fit the container width |
| transcript layout cache | interface guild | wrapping happens on word boundaries inside cells |
| verylongunbreakablewordthatneedssplitting | testing | verify splitting words between grapheme clusters |
`

// nestedTable is markdownTable indented so it belongs to a list item.
var nestedTable = "- " + strings.ReplaceAll(strings.TrimRight(markdownTable, "\n"), "\n", "\n  ") + "\n"

func TestRenderMarkdown_TableFitsWidth(t *testing.T) {
	th := components.DefaultTheme()

	for _, width := range []int{80, 90, 105} {
		t.Run("width="+strconv.Itoa(width), func(t *testing.T) {
			lines := strings.Split(spansText(RenderMarkdown(markdownTable, th, width)), "\n")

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
			for _, word := range []string{"markdown", "container", "boundaries", "grapheme"} {
				assert.Contains(t, flat, word)
			}
		})
	}
}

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
	lines := strings.Split(spansText(RenderMarkdown(markdownTable, th, 0)), "\n")
	wide := 0
	for _, line := range lines {
		wide = max(wide, xui.StringWidth(line, xui.WidthUnicode))
	}
	assert.Greater(t, wide, 105)
}

func TestRenderMarkdown_TableStackedFallback(t *testing.T) {
	th := components.DefaultTheme()
	src := "| A | B | C |\n| --- | --- | --- |\n| one | two | three |\n"

	// Three one-column cells need 3 + 2*3 = 9 columns: below that the rows are
	// stacked as "header: value" pairs, and nothing may exceed the width.
	for _, width := range []int{1, 2, 4, 8} {
		t.Run("width="+strconv.Itoa(width), func(t *testing.T) {
			got := spansText(RenderMarkdown(src, th, width))
			for i, line := range strings.Split(got, "\n") {
				assert.LessOrEqualf(t, xui.StringWidth(line, xui.WidthUnicode), width,
					"line %d wider than container: %q", i, line)
			}
			assert.NotContains(t, got, "│", "stacked layout has no column separators")
			// Values may be broken across lines, but nothing is dropped.
			flat := strings.NewReplacer("\n", "", " ", "").Replace(got)
			for _, want := range []string{"A:one", "B:two", "C:three"} {
				assert.Contains(t, flat, want)
			}
		})
	}

	// The minimum width still gets the horizontal grid: one column per cell
	// plus a separator between them.
	min := 3 + 2*tableSepW
	grid := spansText(RenderMarkdown(src, th, min))
	assert.Contains(t, grid, "│")
	for i, line := range strings.Split(grid, "\n") {
		assert.LessOrEqualf(t, xui.StringWidth(line, xui.WidthUnicode), min,
			"line %d wider than container: %q", i, line)
	}
}

func TestRenderMarkdown_TableUnicodeWidth(t *testing.T) {
	th := components.DefaultTheme()
	// Cyrillic runes are one column wide, CJK ones two: fitting must use
	// display width, not byte or rune count.
	src := `| Компонент | 説明 |
| --- | --- |
| оченьдлинноесловобезпробелов | 表のセルは折り返します |
`
	for _, width := range []int{24, 40} {
		t.Run("width="+strconv.Itoa(width), func(t *testing.T) {
			for i, line := range strings.Split(spansText(RenderMarkdown(src, th, width)), "\n") {
				assert.LessOrEqualf(t, xui.StringWidth(line, xui.WidthUnicode), width,
					"line %d wider than container: %q", i, line)
			}
		})
	}

	// A word with no spaces is cut between grapheme clusters, never mid-cluster.
	for _, line := range wrapCellText("оченьдлинноеслово", 6) {
		assert.LessOrEqual(t, xui.StringWidth(line, xui.WidthUnicode), 6)
	}
}

func TestFitTableWidths(t *testing.T) {
	assert.Equal(t, []int{10, 20}, fitTableWidths([]int{10, 20}, 0, nil), "unbounded keeps natural widths")
	assert.Equal(t, []int{10, 20}, fitTableWidths([]int{10, 20}, 100, nil), "fits: untouched")

	got := fitTableWidths([]int{60, 30, 10}, 80, []int{1, 1, 1})
	total := 0
	for _, w := range got {
		total += w
		assert.Positive(t, w)
	}
	assert.LessOrEqual(t, total+tableSepW*(len(got)-1), 80)
	assert.Equal(t, 10, got[2], "narrow column keeps its width")
	assert.Greater(t, got[0], got[1], "widest column keeps the surplus")
}

func TestFitTableWidths_RespectsGraphemeFloor(t *testing.T) {
	// CJK glyphs are two columns wide; a column holding one must never shrink
	// below 2, even when the grid is at its minimum.
	got := fitTableWidths([]int{2, 2, 2}, 9, []int{2, 2, 2})
	assert.Equal(t, []int{2, 2, 2}, got)
	// When the container cannot fit the floors plus separators, the caller
	// stacks instead — but fitTableWidths still never returns a width below
	// the floor for any column.
	got = fitTableWidths([]int{4, 8}, 8, []int{2, 3})
	for i, w := range got {
		assert.GreaterOrEqualf(t, w, []int{2, 3}[i], "column %d below grapheme floor", i)
	}
}

func TestMaxGraphemeWidth(t *testing.T) {
	assert.Equal(t, 0, maxGraphemeWidth(""))
	assert.Equal(t, 1, maxGraphemeWidth("abc"))
	assert.Equal(t, 2, maxGraphemeWidth("名"))
	assert.Equal(t, 2, maxGraphemeWidth("a名b"))
}

func TestRenderMarkdown_TableCJKMinWidth(t *testing.T) {
	th := components.DefaultTheme()
	// Three two-column glyphs need 3*2 + 2*3 = 12 columns; at 9 the old logic
	// clamped each column to 1 and overflowed to 12. Stacking avoids it.
	src := "| 名 | 值 | 备 |\n| --- | --- | --- |\n| 表 | 表 | 表 |\n"
	for _, width := range []int{9, 11} {
		t.Run("width="+strconv.Itoa(width), func(t *testing.T) {
			got := spansText(RenderMarkdown(src, th, width))
			for i, line := range strings.Split(got, "\n") {
				assert.LessOrEqualf(t, xui.StringWidth(line, xui.WidthUnicode), width,
					"line %d wider than container: %q", i, line)
			}
		})
	}
	// At 12 the horizontal grid fits and is used.
	grid := spansText(RenderMarkdown(src, th, 12))
	assert.Contains(t, grid, "│")
	for i, line := range strings.Split(grid, "\n") {
		assert.LessOrEqualf(t, xui.StringWidth(line, xui.WidthUnicode), 12,
			"line %d wider than container: %q", i, line)
	}
}

func TestWrapCellText(t *testing.T) {
	assert.Equal(t, []string{"alpha beta"}, wrapCellText("alpha beta", 20))
	assert.Equal(t, []string{"alpha", "beta"}, wrapCellText("alpha beta", 9))
	assert.Equal(t, []string{"a", "b"}, wrapCellText("a\nb", 10))
	// A word longer than the column is never left wider than it.
	for _, line := range wrapCellText("unbreakablesingletoken", 6) {
		assert.LessOrEqual(t, xui.StringWidth(line, xui.WidthUnicode), 6)
	}
	// No trailing space is left on a wrapped line.
	for _, line := range wrapCellText("alpha beta", 9) {
		assert.NotEqual(t, ' ', line[len(line)-1], "line ends with a space: %q", line)
	}
}

func TestWrapCellText_OversizedGlyph(t *testing.T) {
	// A single grapheme wider than the column cannot be split; it is kept
	// verbatim — the one case that may exceed the width.
	assert.Equal(t, []string{"名"}, wrapCellText("名", 1))
	assert.Equal(t, []string{"名"}, wrapCellText("名", 2))
}

func TestRenderMarkdown_TableStackedHeaderOnly(t *testing.T) {
	th := components.DefaultTheme()
	// Header-only tables used to vanish in the stacked path; the headers must
	// be emitted on their own.
	got := spansText(RenderMarkdown("Intro\n\n| A | B |\n| --- | --- |\n", th, 4))
	assert.Contains(t, got, "A")
	assert.Contains(t, got, "B")
}

func TestRenderMarkdown_TableQuoteNarrowWidth(t *testing.T) {
	th := components.DefaultTheme()
	// Below 3 columns not even a bare bar plus a wide glyph fits, so the
	// quote drops its prefix entirely to stay inside the container.
	got := spansText(RenderMarkdown("> | 名 | 值 |\n> | --- | --- |\n> | 表 | 表 |\n", th, 2))
	for i, line := range strings.Split(got, "\n") {
		assert.LessOrEqualf(t, xui.StringWidth(line, xui.WidthUnicode), 2,
			"line %d wider than container: %q", i, line)
	}
	// At 3+ the normal two-column prefix is kept.
	wide := spansText(RenderMarkdown("> plain quote", th, 20))
	assert.Contains(t, wide, "▎ ")
}

func TestWrapCellText_KeepsSpacing(t *testing.T) {
	// A cell that already fits is kept verbatim, so runs of spaces (inline code
	// such as `a  b`) are not collapsed.
	assert.Equal(t, []string{"a  b"}, wrapCellText("a  b", 10))
	assert.Equal(t, []string{"a  b"}, wrapCellText("a  b", 4))
	assert.Equal(t, []string{"a  b"}, wrapCellText("a  b", 0), "width <= 0 stays unbounded")
}
