package diffview

import (
	"strconv"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/syntax"
	"github.com/pulseaiclub/phi/internal/util/diffreview"
)

// Styles is the diff color set, after the grammar Zed's diff view established:
// a dim tinted wash over every changed row that reaches across the gutter, and
// a brighter block behind the words that changed inside a replacement line.
// Foreground color alone left the +/- column as the only signal; the wash
// makes a hunk visible from across the screen. The rail (RowPaint.Rail) is
// opt-in: the review pane has no use for a stripe at the screen edge, the
// transcript's inset edit rows do.
//
// Washes are the theme's Success / Destructive RGB scaled toward black — a
// terminal has no alpha, so the pastel is darkened instead. A palette theme
// (Terminal) cannot be dimmed without knowing the terminal background: it
// gets no wash and reverse video for inline marks.
type Styles struct {
	Body         xui.Style // context rows and every class left unnamed below
	Add          xui.Style // added row text
	Delete       xui.Style // deleted row text
	AddWash      xui.Color // dim tint behind added rows; zero = none
	DeleteWash   xui.Color // dim tint behind deleted rows; zero = none
	AddMark      xui.Color // block behind the changed words of an added row
	DeleteMark   xui.Color // block behind the changed words of a deleted row
	GutterText   xui.Style // context line numbers
	Hunk         xui.Style // the "@@ -a,b +c,d" ranges
	HunkContext  xui.Style // the function name after the second @@
	File         xui.Style // file path
	FileStatus   xui.Style // the M / R letter on a file row
	CommitHeader xui.Style
	Meta         xui.Style
	Syntax       syntax.Styles
}

// Strengths of one hue on a dark background. Zed layers the same color with
// alpha (row 0.16, words 0.35 added / 0.8 deleted): deleted words get the
// stronger block because the text is gone and the block has to say where.
const (
	washScale       = 0.30
	addMarkScale    = 0.48
	deleteMarkScale = 0.56
)

// ThemeStyles derives the review pane's styles from th. Diff rows drop the
// bold the Success/Destructive roles carry in the transcript: a whole bold
// file is harder to read than the change itself.
func ThemeStyles(th components.Theme) Styles {
	add := th.Success
	add.Bold = false
	del := th.Destructive
	del.Bold = false
	return Styles{
		Body:         th.Foreground,
		Add:          add,
		Delete:       del,
		AddWash:      shade(th.Success.Fg, washScale),
		DeleteWash:   shade(th.Destructive.Fg, washScale),
		AddMark:      shade(th.Success.Fg, addMarkScale),
		DeleteMark:   shade(th.Destructive.Fg, deleteMarkScale),
		GutterText:   th.Muted,
		Hunk:         th.Muted,
		HunkContext:  th.ToolName,
		File:         th.TitleOrForeground(),
		FileStatus:   th.ToolName,
		CommitHeader: th.IdentityOrSuccess(),
		Meta:         th.Muted,
		Syntax:       syntax.ThemeStyles(th),
	}
}

// shade scales an RGB color toward black by f. Palette and default colors
// return the zero Color: the terminal background is unknown, so no wash can
// be guaranteed to read.
func shade(c xui.Color, f float64) xui.Color {
	if c.Kind != xui.ColorRGB {
		return xui.Color{}
	}
	return xui.RGBColor(
		uint8(float64(c.R)*f), //nolint:gosec // G115: a scaled channel stays within 0..255
		uint8(float64(c.G)*f), //nolint:gosec // G115
		uint8(float64(c.B)*f), //nolint:gosec // G115
	)
}

// IsZero reports whether no style is set, so Paint can derive the defaults from
// the theme it was handed.
func (s Styles) IsZero() bool {
	var zero Styles
	return s == zero
}

// Row is the style of a row's text.
func (s Styles) Row(kind diffreview.RowKind) xui.Style {
	switch kind {
	case diffreview.RowAdd:
		return s.Add
	case diffreview.RowDelete:
		return s.Delete
	case diffreview.RowFile:
		return s.File
	case diffreview.RowHunk:
		return s.Hunk
	case diffreview.RowCommitHeader:
		return s.CommitHeader
	case diffreview.RowCommitMeta, diffreview.RowCommitTrailer, diffreview.RowMeta, diffreview.RowNoNewline:
		return s.Meta
	default:
		return s.Body
	}
}

// RowBg is the wash behind a row: the change tint on added / deleted rows,
// the zero Color everywhere else.
func (s Styles) RowBg(kind diffreview.RowKind) xui.Color {
	switch kind {
	case diffreview.RowAdd:
		return s.AddWash
	case diffreview.RowDelete:
		return s.DeleteWash
	default:
		return xui.Color{}
	}
}

// Rail is the style of the left-edge stripe of a changed row, and whether
// the row has one. Only added and deleted rows carry it: the rail's job is to
// outline the hunk, and a rail on context rows would erase that outline.
// Painted only when RowPaint.Rail is set.
func (s Styles) Rail(kind diffreview.RowKind) (xui.Style, bool) {
	switch kind {
	case diffreview.RowAdd:
		return s.Add, true
	case diffreview.RowDelete:
		return s.Delete, true
	default:
		return xui.Style{}, false
	}
}

// Gutter is the line-number column's style. Changed rows take the row's own
// color so the numbers join the hunk; context rows stay quiet. bg is the wash
// under the whole row, so the gutter never breaks it.
func (s Styles) Gutter(kind diffreview.RowKind, bg xui.Color) xui.Style {
	st := s.GutterText
	switch kind {
	case diffreview.RowAdd:
		st = s.Add
	case diffreview.RowDelete:
		st = s.Delete
	}
	st.Bg = bg
	return st
}

// Status is the style of a file's status letter: added and deleted files take
// the row colors, everything else the cool accent.
func (s Styles) Status(status diffreview.FileStatus) xui.Style {
	switch status {
	case diffreview.FileAdded:
		return s.Add
	case diffreview.FileDeleted:
		return s.Delete
	default:
		return s.FileStatus
	}
}

// InlineMark is the style painted behind a changed run inside a row. With a
// truecolor theme it is the brighter block; on palette colors it falls back to
// reverse video, which needs no knowledge of the background.
func (s Styles) InlineMark(kind diffreview.RowKind) xui.Style {
	var mark xui.Style
	switch kind {
	case diffreview.RowAdd:
		mark.Bg = s.AddMark
	case diffreview.RowDelete:
		mark.Bg = s.DeleteMark
	}
	if mark.Bg.Kind == 0 {
		mark = s.Row(kind)
		mark.Reverse = true
		mark.Bold = true
	}
	return mark
}

// StatSpans is "+N -M" in the add and delete colors — the totals a reviewer
// scans a file list by. A zero side is omitted: a new file shows only "+N",
// and a file without line changes shows nothing at all.
func StatSpans(stat diffreview.Stat, s Styles) []components.Span {
	var spans []components.Span
	if stat.Adds > 0 {
		spans = append(spans, components.Span{Text: "+" + strconv.Itoa(stat.Adds), Style: s.Add})
	}
	if stat.Deletes > 0 {
		if len(spans) > 0 {
			spans = append(spans, components.Span{Text: " "})
		}
		spans = append(spans, components.Span{Text: "-" + strconv.Itoa(stat.Deletes), Style: s.Delete})
	}
	return spans
}
