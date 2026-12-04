package diffview

import (
	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/syntax"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

// Styles is the review pane's color set: one style per row class the painter
// distinguishes. ThemeStyles derives it from the active theme, so a diff can be
// retuned in code — a calmer delete red, a tinted add row — without
// redefining the shared Success/Destructive roles every other widget reads.
//
// A Model carries one, so a caller can pass its own value.
type Styles struct {
	Body         xui.Style // context rows and every class left unnamed below
	Add          xui.Style
	Delete       xui.Style
	AddGutter    xui.Style
	DeleteGutter xui.Style
	GutterText   xui.Style
	Hunk         xui.Style
	File         xui.Style
	CommitHeader xui.Style
	Meta         xui.Style
	Syntax       syntax.Styles
}

// ThemeStyles derives the review pane's styles from th. Diff rows drop the bold
// the Success/Destructive roles carry in the transcript: a whole bold file is
// harder to read than the change itself, so bold is left to the gutter.
func ThemeStyles(th components.Theme) Styles {
	add := th.Success
	add.Bold = false
	del := th.Destructive
	del.Bold = false
	addGutter := th.Success
	addGutter.Bold = true
	delGutter := th.Destructive
	delGutter.Bold = true
	return Styles{
		Body:         th.Foreground,
		Add:          add,
		Delete:       del,
		AddGutter:    addGutter,
		DeleteGutter: delGutter,
		GutterText:   th.Muted,
		Hunk:         th.ToolName,
		File:         th.TitleOrForeground(),
		CommitHeader: th.IdentityOrSuccess(),
		Meta:         th.Muted,
		Syntax:       syntax.ThemeStyles(th),
	}
}

// IsZero reports whether no style is set, so Paint can derive the defaults from
// the theme it was handed.
func (s Styles) IsZero() bool {
	var zero Styles
	return s == zero
}

// Row is the style of a row's text and background.
func (s Styles) Row(kind diffreview.RowKind) xui.Style {
	switch kind {
	case diffreview.RowAdd:
		return s.Add
	case diffreview.RowDelete:
		return s.Delete
	case diffreview.RowHunk:
		return s.Hunk
	case diffreview.RowFile:
		return s.File
	case diffreview.RowCommitHeader:
		return s.CommitHeader
	case diffreview.RowCommitMeta, diffreview.RowCommitTrailer, diffreview.RowMeta, diffreview.RowNoNewline:
		return s.Meta
	default:
		return s.Body
	}
}

// Gutter is the style of the row's line-number column.
func (s Styles) Gutter(kind diffreview.RowKind) xui.Style {
	switch kind {
	case diffreview.RowAdd:
		return s.AddGutter
	case diffreview.RowDelete:
		return s.DeleteGutter
	default:
		return s.GutterText
	}
}

// InlineMark is the style that marks a changed run inside a row: the row's own
// color, reversed and bold, so the run reads as a highlight rather than a
// second row.
func (s Styles) InlineMark(kind diffreview.RowKind) xui.Style {
	st := s.Row(kind)
	st.Reverse = true
	st.Bold = true
	return st
}
