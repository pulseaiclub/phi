// Package editbuf provides the editing core of the /code pane: a caret-driven
// text buffer with undo/redo and word motion, ported from micro's separable
// buffer algorithms. It holds no UI state — every mutating call takes the
// caret and returns the caret after the edit, so the pane stays the single
// owner of scroll and selection.
package editbuf

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// tabSize is the indent unit the editing ops write. Tabs are expanded, not
// inserted: the renderer counts cells per rune, so a raw \t would desync the
// caret from the painted line.
const tabSize = 4

// Loc is a caret position. Col is a byte offset into the line, always on a
// rune boundary — the same convention the /code pane already uses; display
// columns are derived at paint time.
type Loc struct {
	Line int
	Col  int
}

// event is one undoable edit. An event is its own inverse: undo negates the
// kind and re-applies the stored text, the trick micro uses so undo needs no
// separate representation.
type event struct {
	kind  eventKind
	start Loc    // where the edit began
	end   Loc    // insert only: just past the inserted text
	text  string // inserted text, or the removed text
	caret Loc    // caret as it stood before the edit; undo restores it
	at    time.Time
}

type eventKind int

const (
	insertEvent eventKind = iota
	removeEvent
)

// undoWindow is how close two edits must be to undo as one step, so fast
// typing coalesces and a pause starts a fresh step.
const undoWindow = time.Second

// Buffer is an in-memory text file. Lines never carry a trailing newline and
// an empty file is one empty line, so the caret always has a row to sit on.
type Buffer struct {
	lines []string
	undo  []event
	redo  []event
	saved int // undo-stack depth the on-disk copy corresponds to
	now   func() time.Time
}

// New takes ownership of lines.
func New(lines []string) *Buffer {
	return newBuffer(lines, time.Now)
}

func newBuffer(lines []string, now func() time.Time) *Buffer {
	if len(lines) == 0 {
		lines = []string{""}
	}
	return &Buffer{lines: lines, now: now}
}

// Lines borrows the buffer's lines for reading. Edits go through the methods;
// mutating the returned slice corrupts the undo bookkeeping.
func (b *Buffer) Lines() []string { return b.lines }

func (b *Buffer) LineCount() int { return len(b.lines) }

func (b *Buffer) LineText(line int) string {
	if line < 0 || line >= len(b.lines) {
		return ""
	}
	return b.lines[line]
}

// Text joins the buffer the way a save writes it: LF-separated, no trailing
// newline. The pane re-applies the file's original CRLF/EOL format on write.
func (b *Buffer) Text() string { return strings.Join(b.lines, "\n") }

// Type inserts one printable rune at the caret.
func (b *Buffer) Type(c Loc, r rune) Loc {
	if r < 0x20 || r == 0x7f {
		return c // control runes arrive as KeyEnter/KeyTab/etc., never here
	}
	return b.insertAt(c, string(r))
}

// Paste inserts clipboard text as one undoable event, normalized to LF and
// made cell-aligned (see Sanitize).
func (b *Buffer) Paste(c Loc, text string) Loc {
	return b.insertAt(c, Sanitize(text))
}

// Sanitize rewrites pasted text into buffer-safe lines: LF endings, tabs
// expanded to the indent unit for the same cell-alignment reason Tab has, and
// other control runes dropped.
func Sanitize(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\t", strings.Repeat(" ", tabSize))
	var out strings.Builder
	out.Grow(len(text))
	for _, r := range text {
		if r >= 0x20 || r == '\n' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Newline splits the line at the caret and carries the current line's
// indentation over, truncated at the caret — micro's autoindent, so splitting
// inside indentation never doubles it.
func (b *Buffer) Newline(c Loc) Loc {
	c = b.clamp(c)
	return b.insertAt(c, "\n"+leadingIndent(b.lines[c.Line], c.Col))
}

// Backspace deletes backward: one rune, a whole indent step when the caret
// sits on a tab stop inside pure indentation (micro's tab-snap, so backing
// out of a 4-space indent takes one press), or the join to the previous line
// at column zero.
func (b *Buffer) Backspace(c Loc) Loc {
	c = b.clamp(c)
	if c.Col == 0 {
		if c.Line == 0 {
			return c
		}
		return b.removeAt(c, Loc{Line: c.Line - 1, Col: len(b.lines[c.Line-1])}, c)
	}
	s := b.lines[c.Line]
	if n := indentStepBefore(s, c.Col); n > 0 {
		return b.removeAt(c, Loc{Line: c.Line, Col: c.Col - n}, c)
	}
	_, size := utf8.DecodeLastRuneInString(s[:c.Col])
	return b.removeAt(c, Loc{Line: c.Line, Col: c.Col - size}, c)
}

// DeleteForward deletes the rune under the caret; at end of line it joins the
// next line, and at the end of the file it does nothing.
func (b *Buffer) DeleteForward(c Loc) Loc {
	c = b.clamp(c)
	s := b.lines[c.Line]
	if c.Col < len(s) {
		_, size := utf8.DecodeRuneInString(s[c.Col:])
		return b.removeAt(c, c, Loc{Line: c.Line, Col: c.Col + size})
	}
	if c.Line < len(b.lines)-1 {
		return b.removeAt(c, c, Loc{Line: c.Line + 1, Col: 0})
	}
	return c
}

// Tab inserts the indent unit, rounded up to the next tab stop from the
// caret's rune column — micro's InsertTab with tabstospaces on.
func (b *Buffer) Tab(c Loc) Loc {
	c = b.clamp(c)
	n := utf8.RuneCountInString(b.lines[c.Line][:c.Col]) % tabSize
	return b.insertAt(c, strings.Repeat(" ", tabSize-n))
}

// Undo steps back one group of edits — consecutive edits within undoWindow
// undo together — and reports the restored caret.
func (b *Buffer) Undo() (Loc, bool) {
	if len(b.undo) == 0 {
		return Loc{}, false
	}
	last := b.popUndo()
	for len(b.undo) > 0 && last.at.Sub(b.undo[len(b.undo)-1].at) <= undoWindow {
		last = b.popUndo()
	}
	return last.caret, true
}

// Redo re-applies one undone group and reports the caret the edit left off at.
func (b *Buffer) Redo() (Loc, bool) {
	if len(b.redo) == 0 {
		return Loc{}, false
	}
	last := b.popRedo()
	for len(b.redo) > 0 && last.at.Sub(b.redo[len(b.redo)-1].at) <= undoWindow {
		last = b.popRedo()
	}
	if last.kind == insertEvent {
		return last.end, true
	}
	return last.start, true
}

func (b *Buffer) popUndo() event {
	ev := b.undo[len(b.undo)-1]
	b.undo = b.undo[:len(b.undo)-1]
	b.reverse(ev)
	b.redo = append(b.redo, ev)
	return ev
}

func (b *Buffer) popRedo() event {
	ev := b.redo[len(b.redo)-1]
	b.redo = b.redo[:len(b.redo)-1]
	b.apply(ev)
	b.undo = append(b.undo, ev)
	return ev
}

func (b *Buffer) reverse(ev event) {
	if ev.kind == insertEvent {
		b.remove(ev.start, ev.end)
		return
	}
	b.insert(ev.start, ev.text)
}

func (b *Buffer) apply(ev event) {
	if ev.kind == insertEvent {
		b.insert(ev.start, ev.text)
		return
	}
	b.remove(ev.start, ev.end)
}

// MarkSaved records that the buffer now matches its on-disk copy.
func (b *Buffer) MarkSaved() { b.saved = len(b.undo) }

// Dirty reports whether the buffer differs from its on-disk copy. Measuring
// against the save mark, not a content hash, makes "edited then undone past
// the last save" dirty the way an editor should.
func (b *Buffer) Dirty() bool { return len(b.undo) != b.saved }

// insertAt splices text at the caret as one undoable event and returns the
// caret just past it. A fresh edit always discards the redo stack.
func (b *Buffer) insertAt(c Loc, text string) Loc {
	c = b.clamp(c)
	end := b.insert(c, text)
	b.record(event{kind: insertEvent, start: c, end: end, text: text, caret: c, at: b.now()})
	return end
}

// removeAt cuts [start, end) as one undoable event and returns the caret.
func (b *Buffer) removeAt(c, start, end Loc) Loc {
	start, end = b.order(b.clamp(start), b.clamp(end))
	if start == end {
		return c
	}
	text := b.remove(start, end)
	b.record(event{kind: removeEvent, start: start, text: text, caret: c, at: b.now()})
	return start
}

func (b *Buffer) record(ev event) {
	b.undo = append(b.undo, ev)
	b.redo = nil
}

// insert splices text at loc without touching the stacks.
func (b *Buffer) insert(loc Loc, text string) Loc {
	loc = b.clamp(loc)
	parts := strings.Split(text, "\n")
	s := b.lines[loc.Line]
	if len(parts) == 1 {
		b.lines[loc.Line] = s[:loc.Col] + text + s[loc.Col:]
		return Loc{Line: loc.Line, Col: loc.Col + len(text)}
	}
	// Insert every part after the first, then pin the head and the tail onto
	// the original line's two halves.
	out := slices.Insert(b.lines, loc.Line+1, parts[1:]...)
	out[loc.Line] = s[:loc.Col] + parts[0]
	last := loc.Line + len(parts) - 1
	out[last] = parts[len(parts)-1] + s[loc.Col:]
	b.lines = out
	return Loc{Line: last, Col: len(out[last]) - len(s[loc.Col:])}
}

// remove cuts [start, end) without touching the stacks and returns the text.
func (b *Buffer) remove(start, end Loc) string {
	start, end = b.order(b.clamp(start), b.clamp(end))
	if start == end {
		return ""
	}
	removed := b.text(start, end)
	if start.Line == end.Line {
		s := b.lines[start.Line]
		b.lines[start.Line] = s[:start.Col] + s[end.Col:]
		return removed
	}
	joined := b.lines[start.Line][:start.Col] + b.lines[end.Line][end.Col:]
	b.lines = slices.Replace(b.lines, start.Line, end.Line+1, joined)
	return removed
}

// text renders the [start, end) range, joining lines with LF.
func (b *Buffer) text(start, end Loc) string {
	s := b.lines[start.Line]
	if start.Line == end.Line {
		return s[start.Col:end.Col]
	}
	parts := make([]string, 0, end.Line-start.Line+1)
	parts = append(parts, s[start.Col:])
	parts = append(parts, b.lines[start.Line+1:end.Line]...)
	parts = append(parts, b.lines[end.Line][:end.Col])
	return strings.Join(parts, "\n")
}

// clamp pulls a Loc back onto an existing line and a rune boundary.
func (b *Buffer) clamp(l Loc) Loc {
	if len(b.lines) == 0 {
		return Loc{}
	}
	l.Line = clampLine(l.Line, len(b.lines))
	l.Col = snapCol(b.lines[l.Line], l.Col)
	return l
}

// order sorts two Locs so start never sits after end.
func (b *Buffer) order(a, c Loc) (Loc, Loc) {
	if a.Line > c.Line || (a.Line == c.Line && a.Col > c.Col) {
		return c, a
	}
	return a, c
}

func clampLine(line, total int) int {
	return min(max(line, 0), total-1)
}

// snapCol walks a mid-rune offset back to the rune boundary left of it.
func snapCol(s string, col int) int {
	if col <= 0 {
		return 0
	}
	if col > len(s) {
		return len(s)
	}
	for col < len(s) && !utf8.RuneStart(s[col]) {
		col--
	}
	return col
}

// indentStepBefore reports how many bytes to delete when Backspace lands on a
// tab stop inside pure indentation; zero means "delete one rune".
func indentStepBefore(s string, col int) int {
	if col == 0 || col%tabSize != 0 || !isIndentRun(s[:col]) {
		return 0
	}
	return tabSize
}

func isIndentRun(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

// leadingIndent is the run of indentation at the start of s, capped at col so
// a split inside the indentation truncates rather than doubles it.
func leadingIndent(s string, col int) string {
	n := 0
	for n < len(s) {
		r, size := utf8.DecodeRuneInString(s[n:])
		if r != ' ' && r != '\t' {
			break
		}
		n += size
	}
	return s[:min(n, col)]
}

// WordForward returns the next word boundary at or after col: whitespace
// separates words, and a run of punctuation counts as one word (micro's
// WordRight, line-local).
func WordForward(s string, col int) int {
	col = nextRune(s, col)
	for col < len(s) && isSpaceAt(s, col) {
		col = nextRune(s, col)
	}
	if col >= len(s) {
		return col
	}
	if isWord(runeAt(s, col)) {
		for col < len(s) && isWord(runeAt(s, col)) {
			col = nextRune(s, col)
		}
		return col
	}
	for col < len(s) && !isWord(runeAt(s, col)) && !isSpaceAt(s, col) {
		col = nextRune(s, col)
	}
	return col
}

// WordBackward mirrors WordForward: the start of the previous word.
func WordBackward(s string, col int) int {
	col = prevRune(s, col)
	for col >= 0 && isSpaceAt(s, col) {
		col = prevRune(s, col)
	}
	if col < 0 {
		return 0
	}
	class := isWord
	if !isWord(runeAt(s, col)) {
		class = func(r rune) bool { return !isWord(r) && !unicode.IsSpace(r) }
	}
	for col >= 0 && class(runeAt(s, col)) {
		col = prevRune(s, col)
	}
	if col < 0 {
		return 0
	}
	return nextRune(s, col)
}

func runeAt(s string, col int) rune {
	r, _ := utf8.DecodeRuneInString(s[col:])
	return r
}

func nextRune(s string, col int) int {
	_, size := utf8.DecodeRuneInString(s[col:])
	return col + size
}

// prevRune is the byte offset of the rune before col, or -1 at the start.
func prevRune(s string, col int) int {
	if col <= 0 {
		return -1
	}
	_, size := utf8.DecodeLastRuneInString(s[:col])
	return col - size
}

func isSpaceAt(s string, col int) bool {
	return unicode.IsSpace(runeAt(s, col))
}

// isWord follows micro's IsWordChar: letters, digits, underscore, hyphen.
func isWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}
