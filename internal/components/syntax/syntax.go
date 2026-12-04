// Package syntax maps chroma tokens onto the styles the code and diff viewers
// paint with.
package syntax

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
)

// Styles is one style per token class the viewers distinguish. ThemeStyles
// derives it from the active theme; a viewer carries a Styles value, so
// retuning how code reads — a calmer comment, another string color — is one
// struct in code rather than a new role in the shared theme.
type Styles struct {
	Comment xui.Style
	Keyword xui.Style
	String  xui.Style
	Number  xui.Style
	Name    xui.Style // function and class names
	Builtin xui.Style // builtins and decorators
	Error   xui.Style
}

// ThemeStyles derives the token styles from th. Every transform a theme role
// needs to become a token style happens here — a bold keyword, an un-underlined
// link accent — so callers get a value they can pass around verbatim.
func ThemeStyles(th components.Theme) Styles {
	keyword := th.ToolName
	keyword.Bold = true
	str := th.Success
	str.Bold = false
	number := th.Identity
	number.Bold = false
	name := th.Accent
	name.Underline = false
	return Styles{
		Comment: th.Muted,
		Keyword: keyword,
		String:  str,
		Number:  number,
		Name:    name,
		Builtin: th.TitleOrForeground(),
		Error:   th.Destructive,
	}
}

// Style maps one token type onto its style. base is the style of the row the
// token sits on: anything the palette does not name keeps it, so the cursor
// line stays tinted under plain identifiers.
//
// The name and literal tests use chroma's sub-category, not its category:
// numbers, dates and strings share one category, as do functions, classes and
// builtins, so a category test would let the first case eat the rest and leave
// half of this palette with nothing to paint.
func (s Styles) Style(t chroma.TokenType, base xui.Style) xui.Style {
	switch {
	case t.InCategory(chroma.Comment):
		return s.Comment
	case t.InCategory(chroma.Keyword):
		return s.Keyword
	case t.InSubCategory(chroma.LiteralString):
		return s.String
	case t.InSubCategory(chroma.LiteralNumber), t.InSubCategory(chroma.LiteralDate):
		return s.Number
	case t.InSubCategory(chroma.NameFunction), t.InSubCategory(chroma.NameClass):
		return s.Name
	case t.InSubCategory(chroma.NameBuiltin), t.InSubCategory(chroma.NameDecorator):
		return s.Builtin
	case t == chroma.Error:
		return s.Error
	default:
		return base
	}
}

// Spans converts one token line into painted spans, dropping the trailing
// newline chroma leaves on the last token of a line.
func (s Styles) Spans(tokens []chroma.Token, base xui.Style) []components.Span {
	spans := make([]components.Span, 0, len(tokens))
	for _, tok := range tokens {
		text := strings.TrimSuffix(tok.Value, "\n")
		if text == "" {
			continue
		}
		spans = append(spans, components.Span{Text: text, Style: s.Style(tok.Type, base)})
	}
	return spans
}
