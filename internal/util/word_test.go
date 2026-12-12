package util

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

// Cases give the text as one string and positions as byte offsets into it;
// splitPos turns an offset into the (line, column) the motions take, so the
// tables read like cursor positions in an editor.
func splitPos(text string, off int) (line, col int) {
	before := text[:off]
	return strings.Count(before, "\n"), off - (strings.LastIndexByte(before, '\n') + 1)
}

func joinPos(text string, line, col int) int {
	start := 0
	for ; line > 0; line-- {
		start += strings.IndexByte(text[start:], '\n') + 1
	}
	return start + col
}

func TestWordForward(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		big  bool
		from map[int]int // cursor offset -> offset after "w"
	}{
		{"words", "foo bar", false, map[int]int{0: 4, 1: 4, 4: 6, 5: 6, 6: 6, 7: 7}},
		{"punctuation is a word", "foo.bar", false, map[int]int{0: 3, 1: 3, 3: 4, 4: 6, 5: 6, 6: 6, 7: 7}},
		{"leading blanks", "  foo", false, map[int]int{0: 2, 1: 2, 2: 4, 4: 4}},
		{"trailing blanks land on the last blank", "foo   ", false, map[int]int{0: 5, 1: 5, 5: 5, 6: 6}},
		{"tab is blank", "foo\tbar", false, map[int]int{0: 4, 4: 6}},
		{"keyword characters", "foo_1 x", false, map[int]int{0: 6, 2: 6}},
		{"latin-1 letters", "élan x", false, map[int]int{0: 6, 2: 6, 6: 6}},
		{"crosses lines", "foo\nbar", false, map[int]int{0: 4, 2: 4, 3: 4, 4: 6, 6: 6}},
		{"stops on an empty line", "a\n\nb", false, map[int]int{0: 2, 1: 2, 2: 3, 3: 3}},
		{"empty last line is a word", "foo bar\n", false, map[int]int{0: 4, 4: 8, 6: 8, 7: 8, 8: 8}},
		{"vim word-move cases", "foo bar a\n\nfoo bar b", false, map[int]int{8: 10, 10: 11, 19: 19}},
		{"cjk punctuation splits words", "你好，世界", false, map[int]int{0: 6, 3: 6, 6: 9, 9: 12, 12: 12, 15: 15}},
		{"script change splits words", "日本語ひらがな", false, map[int]int{0: 9, 6: 9, 9: 18, 18: 18, 21: 21}},
		{"empty text", "", false, map[int]int{0: 0}},
		{"single character", "x", false, map[int]int{0: 0, 1: 1}},
		{"W folds punctuation", "foo.bar baz", true, map[int]int{0: 8, 3: 8, 8: 10, 10: 10}},
		{"W treats blanks only", "a-b c", true, map[int]int{0: 4, 4: 4}},
		{"W stops on an empty line", "a\n\nb", true, map[int]int{0: 2, 2: 3}},
		{"W parts at an ideographic space", "foo\u3000bar baz", true, map[int]int{0: 6, 3: 6, 6: 10, 9: 10, 10: 12, 13: 13}},
		{"variation selector joins its character", "❤️ x", false, map[int]int{0: 7, 3: 7, 6: 7, 7: 7}},
		{"combining mark joins punctuation", "\"\u0301x", false, map[int]int{0: 3, 1: 3, 3: 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.text, "\n")
			for from, want := range tc.from {
				l, c := splitPos(tc.text, from)
				gl, gc := WordForward(lines, l, c, tc.big)
				require.Equal(t, want, joinPos(tc.text, gl, gc), "w from %d in %q", from, tc.text)
			}
		})
	}
}

func TestWordBackward(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		big  bool
		from map[int]int // cursor offset -> offset after "b"
	}{
		{"words", "foo bar", false, map[int]int{0: 0, 1: 0, 4: 0, 5: 4, 6: 4, 7: 4}},
		{"punctuation is a word", "foo.bar", false, map[int]int{2: 0, 3: 0, 4: 3, 7: 4}},
		{"leading blanks", "  foo", false, map[int]int{2: 0, 4: 2, 5: 2}},
		{"trailing blanks", "foo   ", false, map[int]int{4: 0, 6: 0}},
		{"crosses lines", "foo\nbar", false, map[int]int{2: 0, 4: 0, 5: 4, 6: 4}},
		{"stops on an empty line", "a\n\nb", false, map[int]int{1: 0, 2: 0, 3: 2}},
		{"leading empty line", "\nfoo", false, map[int]int{1: 0, 3: 1}},
		{"blank line at start", "  \nfoo bar", false, map[int]int{3: 0, 4: 3, 5: 3, 6: 3}},
		{"stops on an empty line", "one two\n\nfoo bar", false, map[int]int{9: 8, 8: 4, 12: 9, 13: 9, 15: 13, 4: 0}},
		{"skips a blank line", "one two\n  \nfoo bar", false, map[int]int{8: 4, 9: 4, 10: 4, 11: 4, 12: 11, 13: 11, 15: 11, 17: 15}},
		{"from the end of the text", "foo bar", false, map[int]int{7: 4}},
		{"cjk punctuation splits words", "你好，世界", false, map[int]int{15: 9, 12: 9, 9: 6, 6: 0}},
		{"script change splits words", "日本語ひらがな", false, map[int]int{21: 9, 18: 9, 12: 9, 9: 0, 6: 0}},
		{"empty text", "", false, map[int]int{0: 0}},
		{"single character", "x", false, map[int]int{0: 0, 1: 0}},
		{"B folds punctuation", "foo.bar baz", true, map[int]int{8: 0, 11: 8}},
		{"B stops on an empty line", "a\n\nb", true, map[int]int{3: 2}},
		{"B parts at an ideographic space", "foo\u3000bar baz", true, map[int]int{3: 0, 6: 0, 7: 6, 9: 6, 10: 6, 13: 10}},
		{"variation selector joins its character", "❤️ x", false, map[int]int{3: 0, 6: 0, 7: 0, 8: 7}},
		{"combining mark joins punctuation", "\"\u0301x", false, map[int]int{1: 0, 3: 0, 4: 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.text, "\n")
			for from, want := range tc.from {
				l, c := splitPos(tc.text, from)
				gl, gc := WordBackward(lines, l, c, tc.big)
				require.Equal(t, want, joinPos(tc.text, gl, gc), "b from %d in %q", from, tc.text)
			}
		})
	}
}

// Walking every offset of the samples must stay inside the text, on rune
// boundaries, and move in the motion's direction only.
func TestWordMotionsStayOnRuneBoundaries(t *testing.T) {
	for _, text := range []string{"", "x", "foo bar", "a\n\nb", "  \nfoo bar\n", "你好，world!x", "foo.bar\n\n", "❤️ x", "\"\u0301x"} {
		lines := strings.Split(text, "\n")
		for cur := 0; cur <= len(text); cur++ {
			if cur < len(text) && !utf8.RuneStart(text[cur]) {
				continue
			}
			l, c := splitPos(text, cur)
			fl, fc := WordForward(lines, l, c, false)
			bl, bc := WordBackward(lines, l, c, false)
			fwd, back := joinPos(text, fl, fc), joinPos(text, bl, bc)
			require.GreaterOrEqual(t, fwd, cur, "w from %d in %q", cur, text)
			require.LessOrEqual(t, back, cur, "b from %d in %q", cur, text)
			for _, got := range []int{fwd, back} {
				require.True(
					t,
					got == len(text) || utf8.RuneStart(text[got]),
					"offset %d splits a rune in %q",
					got,
					text,
				)
			}
		}
	}
}

func TestWordMotionsClampOutOfRangeCursor(t *testing.T) {
	lines := strings.Split("foo bar", "\n")
	l, c := WordForward(lines, 5, 99, false)
	require.Equal(t, 0, l)
	require.Equal(t, len("foo bar"), c, "past the end behaves like the end")
	_, c = WordBackward(lines, 5, 99, false)
	require.Equal(t, len("foo "), c)
	l, c = WordBackward(lines, -1, -1, false)
	require.Equal(t, 0, l)
	require.Equal(t, 0, c, "before the start behaves like the start")
}

// A stray continuation byte at the start of a line has no rune start to snap
// back to; the motions must stay inside the buffer instead of scanning before it.
func TestWordMotionsSurviveInvalidUTF8(t *testing.T) {
	motions := []struct {
		name string
		move func([]string, int, int, bool) (int, int)
		big  bool
	}{
		{"w", WordForward, false},
		{"W", WordForward, true},
		{"b", WordBackward, false},
		{"B", WordBackward, true},
	}
	for _, text := range []string{"\x80x", "\x80\x80", "a\x80b", "\xe4\xbd", "\x80\nfoo"} {
		lines := strings.Split(text, "\n")
		for cur := 0; cur <= len(text); cur++ {
			l, c := splitPos(text, cur)
			for _, m := range motions {
				var gl, gc int
				require.NotPanics(t, func() { gl, gc = m.move(lines, l, c, m.big) },
					"%s from %d in %q", m.name, cur, text)
				require.GreaterOrEqual(t, gl, 0, "%s from %d in %q", m.name, cur, text)
				require.Less(t, gl, len(lines), "%s from %d in %q", m.name, cur, text)
				require.GreaterOrEqual(t, gc, 0, "%s from %d in %q", m.name, cur, text)
				require.LessOrEqual(t, gc, len(lines[gl]), "%s from %d in %q", m.name, cur, text)
			}
		}
	}
	// A stray byte reads as RuneError, a one-byte word character.
	gl, gc := WordForward([]string{"\x80x"}, 0, 0, false)
	require.Equal(t, 0, gl)
	require.Equal(t, 1, gc, "w moves onto the next character")
	gl, gc = WordBackward([]string{"\x80x"}, 0, 0, false)
	require.Equal(t, 0, gl)
	require.Equal(t, 0, gc, "b at the start of the buffer stays put")
}
