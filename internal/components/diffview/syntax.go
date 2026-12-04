package diffview

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

const highlightRowLimit = 5000

type syntaxLine struct {
	rowIndex int
	fileName string
	code     string
	kind     diffreview.RowKind
}

// HighlightRows tokenizes code lines per file side, painting each token with st.
// Large diffs skip highlighting.
func HighlightRows(rows []diffreview.Row, st Styles) map[int][]components.Span {
	if len(rows) > highlightRowLimit {
		return nil
	}
	out := make(map[int][]components.Span, len(rows))
	var oldSide, newSide []syntaxLine
	flush := func() {
		highlightSide(oldSide, st, out)
		highlightSide(newSide, st, out)
		oldSide, newSide = nil, nil
	}
	for i, row := range rows {
		switch row.Kind {
		case diffreview.RowHunk, diffreview.RowFile, diffreview.RowMeta, diffreview.RowPreamble,
			diffreview.RowCommitHeader, diffreview.RowCommitMeta, diffreview.RowCommitMessage,
			diffreview.RowCommitTrailer, diffreview.RowBlank:
			flush()
		}
		if row.Code == "" {
			continue
		}
		line := syntaxLine{rowIndex: i, fileName: row.FileName, code: row.Code, kind: row.Kind}
		switch row.Kind {
		case diffreview.RowContext:
			oldSide = append(oldSide, line)
			newSide = append(newSide, line)
		case diffreview.RowDelete:
			oldSide = append(oldSide, line)
		case diffreview.RowAdd:
			newSide = append(newSide, line)
		}
	}
	flush()
	return out
}

func highlightSide(lines []syntaxLine, st Styles, out map[int][]components.Span) {
	if len(lines) == 0 {
		return
	}
	lexer := lexers.Match(lines[0].fileName)
	if lexer == nil || lexer == lexers.Fallback {
		return
	}
	lexer = chroma.Coalesce(lexer)
	var src strings.Builder
	for _, line := range lines {
		src.WriteString(line.code)
		src.WriteByte('\n')
	}
	it, err := lexer.Tokenise(nil, src.String())
	if err != nil {
		return
	}
	tokenLines := chroma.SplitTokensIntoLines(it.Tokens())
	for i, line := range lines {
		if i >= len(tokenLines) {
			continue
		}
		spans := st.Syntax.Spans(tokenLines[i], st.Row(line.kind))
		if len(spans) > 0 {
			out[line.rowIndex] = spans
		}
	}
}

func applyInline(
	spans []components.Span,
	code string,
	inline []diffreview.InlineSpan,
	mark xui.Style,
) []components.Span {
	if len(inline) == 0 {
		return spans
	}
	if len(spans) == 0 {
		spans = []components.Span{{Text: code, Style: mark}}
	}
	type cut struct {
		start, end int
		style      xui.Style
	}
	var cuts []cut
	off := 0
	for _, sp := range spans {
		end := off + len(sp.Text)
		cuts = append(cuts, cut{start: off, end: end, style: sp.Style})
		off = end
	}
	out := make([]components.Span, 0, len(spans)+len(inline))
	for _, c := range cuts {
		pos := c.start
		for pos < c.end {
			next := c.end
			st := c.style
			for _, in := range inline {
				if in.Start >= c.end || in.End <= pos {
					continue
				}
				if in.Start > pos && in.Start < next {
					next = in.Start
					st = c.style
				} else if in.Start <= pos && in.End > pos {
					if in.End < next {
						next = in.End
					}
					st = mark
					st.Fg = c.style.Fg
					break
				}
			}
			if next <= pos {
				next = pos + 1
			}
			if next > len(code) {
				next = len(code)
			}
			if next > c.end {
				next = c.end
			}
			if next > pos {
				out = append(out, components.Span{Text: code[pos:next], Style: st})
			}
			pos = next
		}
	}
	return out
}
