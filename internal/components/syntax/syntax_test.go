package syntax

import (
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"

	"github.com/pulseaiclub/phi/internal/components"
)

func TestThemeStylesMapsTokenClassesOntoThemeRoles(t *testing.T) {
	th := components.DefaultTheme()
	st := ThemeStyles(th)

	assert.Equal(t, th.Muted, st.Comment)
	assert.Equal(t, th.Destructive, st.Error)
	assert.Equal(t, th.TitleOrForeground(), st.Builtin)

	keyword := th.ToolName
	keyword.Bold = true
	assert.Equal(t, keyword, st.Keyword, "keywords are the tool accent, bold")

	str := th.Success
	str.Bold = false
	assert.Equal(t, str, st.String, "strings drop the success role's bold")

	number := th.Identity
	number.Bold = false
	assert.Equal(t, number, st.Number)

	name := th.Accent
	name.Underline = false
	assert.Equal(t, name, st.Name, "function names lose the link underline")
}

func TestStyleKeepsTheRowStyleForUnnamedTokens(t *testing.T) {
	base := xui.Style{Fg: xui.RGBColor(1, 2, 3), Bg: xui.RGBColor(4, 5, 6)}

	got := ThemeStyles(components.DefaultTheme()).Style(chroma.Operator, base)

	assert.Equal(t, base, got)
}

func TestStyleMapsCategories(t *testing.T) {
	st := ThemeStyles(components.DefaultTheme())

	assert.Equal(t, st.Comment, st.Style(chroma.CommentSingle, xui.Style{}))
	assert.Equal(t, st.Keyword, st.Style(chroma.KeywordType, xui.Style{}))
	assert.Equal(t, st.String, st.Style(chroma.LiteralString, xui.Style{}))
	assert.Equal(t, st.Number, st.Style(chroma.LiteralNumber, xui.Style{}))
	assert.Equal(t, st.Name, st.Style(chroma.NameClass, xui.Style{}))
	assert.Equal(t, st.Name, st.Style(chroma.NameFunction, xui.Style{}))
	assert.Equal(t, st.Builtin, st.Style(chroma.NameBuiltin, xui.Style{}))
	assert.Equal(t, st.Error, st.Style(chroma.Error, xui.Style{}))
}

func TestSpansDropsTrailingNewlineAndEmptyTokens(t *testing.T) {
	st := ThemeStyles(components.DefaultTheme())
	tokens := []chroma.Token{
		{Type: chroma.KeywordNamespace, Value: "package"},
		{Type: chroma.Text, Value: " "},
		{Type: chroma.Text, Value: ""},
		{Type: chroma.NameOther, Value: "main\n"},
	}

	spans := st.Spans(tokens, xui.Style{})

	var sb strings.Builder
	for _, sp := range spans {
		sb.WriteString(sp.Text)
	}
	assert.Equal(t, "package main", sb.String())
}
