package codeview

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/pulseaiclub/phi/internal/components"
)

// highlightRowLimit caps chroma work on huge files. Beyond it the pane stays
// plain: tokenising a 100k-line file costs more than the viewport shows.
const highlightRowLimit = 5000

// Highlight tokenises lines with chroma for the given path, painting each token
// with st. Returns nil for unknown languages, empty input, or more than 5000
// lines.
func Highlight(path string, lines []string, st Styles) map[int][]components.Span {
	if len(lines) == 0 || len(lines) > highlightRowLimit || strings.TrimSpace(path) == "" {
		return nil
	}
	lexer := lexers.Match(path)
	if lexer == nil || lexer == lexers.Fallback {
		return nil
	}
	lexer = chroma.Coalesce(lexer)
	var src strings.Builder
	for _, line := range lines {
		src.WriteString(line)
		src.WriteByte('\n')
	}
	it, err := lexer.Tokenise(nil, src.String())
	if err != nil {
		return nil
	}
	tokenLines := chroma.SplitTokensIntoLines(it.Tokens())
	out := make(map[int][]components.Span, len(lines))
	for i := range lines {
		if i >= len(tokenLines) {
			break
		}
		spans := st.Syntax.Spans(tokenLines[i], st.Row)
		if len(spans) > 0 {
			out[i] = spans
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
