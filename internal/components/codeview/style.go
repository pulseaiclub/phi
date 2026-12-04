package codeview

import (
	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/syntax"
)

// Styles is the file viewer's color set: the surface to retune when the source
// should read differently — a quieter gutter, another cursor wash, a calmer
// comment — without borrowing a role from the shared theme.
//
// A Model carries one, so a caller can pass its own value; ThemeStyles builds
// the default from the active palette.
type Styles struct {
	Row      xui.Style // body text
	CursorBg xui.Color // wash behind the cursor line; nil = no wash
	Gutter   xui.Style // line numbers
	Rule     xui.Style // the rule between line number and code
	Syntax   syntax.Styles
}

// ThemeStyles derives the viewer's styles from th.
func ThemeStyles(th components.Theme) Styles {
	return Styles{
		Row:      th.Foreground,
		CursorBg: th.SelectionBg.Bg,
		Gutter:   th.Muted,
		Rule:     th.Border,
		Syntax:   syntax.ThemeStyles(th),
	}
}

// IsZero reports whether no style is set, so Paint can derive the defaults
// from the theme it was handed.
func (s Styles) IsZero() bool {
	var zero Styles
	return s == zero
}

// row is the row background and text style. The cursor line carries the
// selection wash — the same convention diffview uses for its active row — so
// the eye finds the caret line without a second background role creeping into
// the theme.
func (s Styles) row(cursor bool) xui.Style {
	st := s.Row
	if cursor {
		st.Bg = s.CursorBg
	}
	return st
}

// gutter keeps line numbers quiet so the code stays the subject, while
// inheriting the row wash: a washed cursor line must not break at the gutter.
func (s Styles) gutter(row xui.Style) xui.Style {
	st := s.Gutter
	st.Bg = row.Bg
	return st
}

// rule is the separator drawn between the line number and the code.
func (s Styles) rule(row xui.Style) xui.Style {
	st := s.Rule
	st.Bg = row.Bg
	return st
}
