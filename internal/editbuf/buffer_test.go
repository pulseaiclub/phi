package editbuf

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stepClock hands out times a fixed interval apart, so tests control undo
// grouping: the default step keeps edits in one group, a big jump splits them.
type stepClock struct {
	step time.Duration
	at   time.Time
}

func newStepClock(step time.Duration) *stepClock {
	return &stepClock{step: step, at: time.Unix(0, 0)}
}

func (c *stepClock) Now() time.Time {
	c.at = c.at.Add(c.step)
	return c.at
}

func newTestBuffer(lines []string) (*Buffer, *stepClock) {
	clk := newStepClock(100 * time.Millisecond)
	return newBuffer(lines, clk.Now), clk
}

func loc(line, col int) Loc { return Loc{Line: line, Col: col} }

func lines(b *Buffer) []string { return b.Lines() }

func TestNewNormalizesEmptyToBlankLine(t *testing.T) {
	b := New(nil)
	assert.Equal(t, []string{""}, lines(b), "the caret needs a row to sit on")
	assert.Equal(t, "", b.Text())
}

func TestTypeInsertsRunesAndAdvancesCaret(t *testing.T) {
	b, _ := newTestBuffer([]string{""})
	c := loc(0, 0)
	for _, r := range "hi 中文" {
		c = b.Type(c, r)
	}
	assert.Equal(t, []string{"hi 中文"}, lines(b))
	assert.Equal(t, loc(0, len("hi 中文")), c, "the caret lands past the last rune in bytes")
}

func TestTypeIgnoresControlRunes(t *testing.T) {
	b, _ := newTestBuffer([]string{"ok"})
	c := b.Type(loc(0, 0), '\n')
	assert.Equal(t, []string{"ok"}, lines(b))
	assert.Equal(t, loc(0, 0), c)
}

func TestInsertMidLine(t *testing.T) {
	b, _ := newTestBuffer([]string{"hello world"})
	c := b.insertAt(loc(0, 5), ",")
	assert.Equal(t, []string{"hello, world"}, lines(b))
	assert.Equal(t, loc(0, 6), c)
}

func TestInsertClampsMidRuneColToLeftBoundary(t *testing.T) {
	b, _ := newTestBuffer([]string{"中文"})
	// 1 is the middle of the two-byte 中; the insert must not split it.
	b.insertAt(loc(0, 1), "x")
	assert.Equal(t, []string{"x中文"}, lines(b))
}

func TestNewlineCarriesIndentAndSplits(t *testing.T) {
	b, _ := newTestBuffer([]string{"    body()"})

	c := b.Newline(loc(0, 9))
	assert.Equal(t, []string{"    body(", "    )"}, lines(b))
	assert.Equal(t, loc(1, 4), c)
}

func TestNewlineInsideIndentTruncatesIndent(t *testing.T) {
	b, _ := newTestBuffer([]string{"    body()"})
	c := b.Newline(loc(0, 2))
	assert.Equal(t, []string{"  ", "    body()"}, lines(b), "splitting inside indentation must not double it")
	assert.Equal(t, loc(1, 2), c)
}

func TestNewlineOnBlankLineStaysBlank(t *testing.T) {
	b, _ := newTestBuffer([]string{""})
	c := b.Newline(loc(0, 0))
	assert.Equal(t, []string{"", ""}, lines(b))
	assert.Equal(t, loc(1, 0), c)
}

func TestBackspaceDeletesRuneBehindCaret(t *testing.T) {
	b, _ := newTestBuffer([]string{"abc"})
	c := b.Backspace(loc(0, 2))
	assert.Equal(t, []string{"ac"}, lines(b))
	assert.Equal(t, loc(0, 1), c)
}

func TestBackspaceJoinsPreviousLineAtColZero(t *testing.T) {
	b, _ := newTestBuffer([]string{"one", "two"})
	c := b.Backspace(loc(1, 0))
	assert.Equal(t, []string{"onetwo"}, lines(b))
	assert.Equal(t, loc(0, 3), c)
}

func TestBackspaceAtStartOfFileDoesNothing(t *testing.T) {
	b, _ := newTestBuffer([]string{"", "x"})
	c := b.Backspace(loc(0, 0))
	assert.Equal(t, []string{"", "x"}, lines(b))
	assert.Equal(t, loc(0, 0), c)
}

func TestBackspaceSnapsIndentSteps(t *testing.T) {
	b, _ := newTestBuffer([]string{"        code"})
	c := b.Backspace(loc(0, 8))
	assert.Equal(t, []string{"    code"}, lines(b), "on a tab stop inside indentation a whole step goes")
	assert.Equal(t, loc(0, 4), c)
}

func TestBackspaceInsideIndentIsRuneWise(t *testing.T) {
	b, _ := newTestBuffer([]string{"    code"})
	c := b.Backspace(loc(0, 3))
	assert.Equal(t, []string{"   code"}, lines(b), "off a tab stop only one space goes")
	assert.Equal(t, loc(0, 2), c)
}

func TestBackspaceAfterCodeDeletesOneRune(t *testing.T) {
	b, _ := newTestBuffer([]string{"code()"})
	c := b.Backspace(loc(0, 4))
	assert.Equal(t, []string{"cod()"}, lines(b))
	assert.Equal(t, loc(0, 3), c)
}

func TestDeleteForwardRemovesRuneUnderCaret(t *testing.T) {
	b, _ := newTestBuffer([]string{"abc"})
	c := b.DeleteForward(loc(0, 1))
	assert.Equal(t, []string{"ac"}, lines(b))
	assert.Equal(t, loc(0, 1), c)
}

func TestDeleteForwardJoinsNextLineAtEOL(t *testing.T) {
	b, _ := newTestBuffer([]string{"one", "two"})
	c := b.DeleteForward(loc(0, 3))
	assert.Equal(t, []string{"onetwo"}, lines(b))
	assert.Equal(t, loc(0, 3), c)
}

func TestDeleteForwardAtEOFDoesNothing(t *testing.T) {
	b, _ := newTestBuffer([]string{"one", "two"})
	c := b.DeleteForward(loc(1, 3))
	assert.Equal(t, []string{"one", "two"}, lines(b))
	assert.Equal(t, loc(1, 3), c)
}

func TestTabMovesToNextTabStop(t *testing.T) {
	b, _ := newTestBuffer([]string{"ab"})
	c := b.Tab(loc(0, 2))
	assert.Equal(t, []string{"ab  "}, lines(b))
	assert.Equal(t, loc(0, 4), c)
}

func TestTabInsideTextRoundsUpToStop(t *testing.T) {
	b, _ := newTestBuffer([]string{"x"})
	c := b.Tab(loc(0, 1))
	assert.Equal(t, []string{"x   "}, lines(b))
	assert.Equal(t, loc(0, 4), c)
}

func TestPasteInsertsMultilineAsOneEvent(t *testing.T) {
	b, _ := newTestBuffer([]string{"ab"})
	c := b.Paste(loc(0, 1), "x\r\n\ty\x07")
	assert.Equal(t, []string{"ax", "    yb"}, lines(b), "CRLF normalizes, tabs expand, control runes drop")
	assert.Equal(t, loc(1, 5), c)
	assert.Len(t, b.undo, 1, "a paste is one undo step")
}

func TestSanitizeForms(t *testing.T) {
	assert.Equal(t, "a\nb", Sanitize("a\r\nb"))
	assert.Equal(t, "a\nb", Sanitize("a\rb"))
	assert.Equal(t, "a    b", Sanitize("a\tb"))
	assert.Equal(t, "ab", Sanitize("a\x00b\x1b"))
	assert.Equal(t, "", Sanitize(""))
}

func TestUndoRestoresTextAndCaret(t *testing.T) {
	b, clk := newTestBuffer([]string{""})
	clk.step = 2 * time.Second // every edit is its own undo step
	c := b.Type(loc(0, 0), 'a')
	c = b.Type(c, 'b')
	b.Type(c, 'c')
	got, ok := b.Undo()
	require.True(t, ok)
	assert.Equal(t, []string{"ab"}, lines(b))
	assert.Equal(t, loc(0, 2), got, "undo restores the caret the undone edit started from")
}

func TestUndoGroupsFastEdits(t *testing.T) {
	b, _ := newTestBuffer([]string{"x"})
	c := b.Type(loc(0, 1), 'a')
	b.Type(c, 'b')
	_, ok := b.Undo()
	require.True(t, ok)
	assert.Equal(t, []string{"x"}, lines(b), "typing within the window undoes as one step")
	_, ok = b.Undo()
	assert.False(t, ok)
}

func TestUndoSplitsEditsAcrossTheWindow(t *testing.T) {
	b, _ := newTestBuffer([]string{"x"})
	clk := newStepClock(2 * time.Second)
	b.now = clk.Now
	c := b.Type(loc(0, 1), 'a')
	b.Type(c, 'b')
	_, ok := b.Undo()
	require.True(t, ok)
	assert.Equal(t, []string{"xa"}, lines(b), "a pause starts a fresh undo step")
}

func TestUndoRemovesAndInsertsRestoreRemovedText(t *testing.T) {
	b, clk := newTestBuffer([]string{"abc", "def"})
	clk.step = 2 * time.Second // every edit is its own undo step
	b.Backspace(loc(1, 0))     // join
	b.Backspace(loc(0, 4))
	assert.Equal(t, []string{"abcef"}, lines(b))
	got, ok := b.Undo()
	require.True(t, ok)
	assert.Equal(t, []string{"abcdef"}, lines(b))
	assert.Equal(t, loc(0, 4), got, "the caret returns to where the delete started")
}

func TestRedoReappliesUndoneEdits(t *testing.T) {
	b, _ := newTestBuffer([]string{"x"})
	c := b.Type(loc(0, 1), 'a')
	b.Type(c, 'b')
	_, ok := b.Undo()
	require.True(t, ok)
	got, ok := b.Redo()
	require.True(t, ok)
	assert.Equal(t, []string{"xab"}, lines(b))
	assert.Equal(t, loc(0, 3), got)
}

func TestRedoGroupMirrorsUndoGroup(t *testing.T) {
	b, _ := newTestBuffer([]string{""})
	clk := newStepClock(100 * time.Millisecond)
	b.now = clk.Now
	c := b.Type(loc(0, 0), 'a')
	b.Type(c, 'b')
	b.Undo()
	b.Redo()
	assert.Equal(t, []string{"ab"}, lines(b), "one redo step covers the whole undone group")
}

func TestFreshEditClearsRedo(t *testing.T) {
	b, _ := newTestBuffer([]string{""})
	c := b.Type(loc(0, 0), 'a')
	b.Undo()
	b.Type(c, 'z')
	_, ok := b.Redo()
	assert.False(t, ok, "a new edit after undo kills the redo branch")
	assert.Equal(t, []string{"z"}, lines(b))
}

func TestUndoOfMultilineInsertRestoresStructure(t *testing.T) {
	b, _ := newTestBuffer([]string{"ab"})
	b.Paste(loc(0, 1), "1\n2\n3")
	assert.Equal(t, []string{"a1", "2", "3b"}, lines(b))
	_, ok := b.Undo()
	require.True(t, ok)
	assert.Equal(t, []string{"ab"}, lines(b))
}

func TestUndoEmptyAndRedoEmptyAreNoOps(t *testing.T) {
	b, _ := newTestBuffer([]string{"x"})
	_, ok := b.Undo()
	assert.False(t, ok)
	_, ok = b.Redo()
	assert.False(t, ok)
}

func TestDirtyTracksTheSaveMark(t *testing.T) {
	b, clk := newTestBuffer([]string{""})
	clk.step = 2 * time.Second // every edit is its own undo step
	assert.False(t, b.Dirty())

	b.Type(loc(0, 0), 'a')
	assert.True(t, b.Dirty())

	b.MarkSaved()
	assert.False(t, b.Dirty())

	b.Type(loc(0, 1), 'b')
	assert.True(t, b.Dirty())

	b.Undo() // back to the saved content
	assert.False(t, b.Dirty(), "undoing past the save mark returns to clean")

	b.Undo() // before the save mark
	assert.True(t, b.Dirty(), "content older than the last save differs from disk")

	b.MarkSaved()
	assert.False(t, b.Dirty())
}

func TestRemoveReturnsSpanningText(t *testing.T) {
	b, _ := newTestBuffer([]string{"aa", "bb", "cc"})
	removed := b.remove(loc(0, 1), loc(2, 1))
	assert.Equal(t, "a\nbb\nc", removed)
	assert.Equal(t, []string{"ac"}, lines(b))
}

func TestTextJoinsWithoutTrailingNewline(t *testing.T) {
	b, _ := newTestBuffer([]string{"a", "b"})
	assert.Equal(t, "a\nb", b.Text())
}

func TestWordForwardBoundaries(t *testing.T) {
	tests := []struct {
		name string
		line string
		col  int
		want int
	}{
		{"from word start to word end", "foo bar", 0, 3},
		{"from word end to next start", "foo bar", 3, 7},
		{"mid word to word end", "foo bar", 1, 3},
		{"word start hops the punctuation run", "a(bc)d", 0, 2},
		{"from punctuation start to word after it", "a(bc)d", 1, 4},
		{"word end before trailing whitespace", "foo   ", 0, 3},
		{"at end stays", "foo", 3, 3},
		{"multi-byte runes step whole", "中文 x", 0, len("中文")},
		{"underscore is a word rune", "a_b c", 0, 3},
		{"hyphen is a word rune", "a-b c", 0, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, WordForward(tt.line, tt.col))
		})
	}
}

func TestWordBackwardBoundaries(t *testing.T) {
	tests := []struct {
		name string
		line string
		col  int
		want int
	}{
		{"from word end to word start", "foo bar", 6, 4},
		{"from next start to previous start", "foo bar", 4, 0},
		{"mid word to word start", "foo bar", 5, 4},
		{"punctuation run back to its start", "a(bc)d", 2, 1},
		{"from close paren back over inner word", "a(bc)d", 4, 2},
		{"from punctuation start back over word", "a(bc)d", 1, 0},
		{"at start stays", "foo", 0, 0},
		{"skips whitespace run", "a   b", 4, 0},
		{"multi-byte runes step whole", "中文 x", len("中文 x"), len("中文 x") - 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, WordBackward(tt.line, tt.col))
		})
	}
}
