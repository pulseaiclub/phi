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
	Row       xui.Style // body text
	CursorBg  xui.Color // wash behind the cursor line; nil = no wash
	Gutter    xui.Style // line numbers
	Rule      xui.Style // the rule between line number and code
	Search    xui.Style // wash behind live search hits
	HelpBg    xui.Color // first shortcut segment; zero = terminal gray
	HelpAltBg xui.Color // alternating shortcut segment; zero = derived from HelpBg
	Syntax    syntax.Styles
}

// ThemeStyles derives the viewer's styles from th.
func ThemeStyles(th components.Theme) Styles {
	return Styles{
		Row:      th.Foreground,
		CursorBg: th.SelectionBg.Bg,
		Gutter:   th.Muted,
		Rule:     th.Border,
		// A hit is a flag the eye must catch preattentively, so the theme's
		// warning amber becomes a full wash behind near-black text instead of
		// a quiet foreground accent.
		Search:    xui.Style{Fg: xui.IndexedColor(0), Bg: th.Warning.Fg},
		HelpBg:    helpBg(th.SelectionBg.Bg),
		HelpAltBg: alternateHelpBg(helpBg(th.SelectionBg.Bg)),
		Syntax:    syntax.ThemeStyles(th),
	}
}

// helpBg uses quiet charcoal rather than the selection blue: help is ambient
// chrome, not selected content. Palette themes keep their native gray ramp.
func helpBg(c xui.Color) xui.Color {
	switch c.Kind {
	case xui.ColorRGB:
		return xui.RGBColor(0x3a, 0x3d, 0x42)
	case xui.ColorIndex:
		if c.Index < 16 {
			return xui.IndexedColor(238)
		}
	}
	return c
}

// alternateHelpBg keeps adjacent segments in one hue. Dark palettes get a
// lifted alternate; light palettes get a shade so their dark keycaps stay
// readable. Indexed themes move between the normal and bright color pair.
func alternateHelpBg(c xui.Color) xui.Color {
	switch c.Kind {
	case xui.ColorRGB:
		scale := 1.28
		if int(c.R)*299+int(c.G)*587+int(c.B)*114 > 128000 {
			scale = 0.78
		}
		channel := func(v uint8) uint8 {
			return uint8(min(float64(v)*scale, 255)) //nolint:gosec // G115: clamped to a color channel
		}
		return xui.RGBColor(channel(c.R), channel(c.G), channel(c.B))
	case xui.ColorIndex:
		if c.Index < 8 {
			return xui.IndexedColor(c.Index + 8)
		}
		if c.Index < 16 {
			return xui.IndexedColor(c.Index - 8)
		}
	}
	return c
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
