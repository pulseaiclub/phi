package util

import (
	"sort"
	"unicode"
	"unicode/utf8"
)

// Word motions over a buffer of lines, modeled on Vim's w and b. Characters
// fall into three classes — blank, punctuation, keyword — and a word boundary
// is any transition between classes, so "foo.bar" is three words while
// "foo bar" is two. Positions are a line index and a byte column; a column
// equal to the line length is the spot past its last character, which counts
// as blank. Motions cross lines, and an empty line counts as a word that w
// and b stop on.

const (
	classBlank = iota
	classPunct
	classWord
)

// Step results shared by the motions: where a one-character step landed.
const (
	stepEOF      = -1 // already at the edge of the buffer; the position did not move
	stepInLine   = 0  // landed on a character of the same line
	stepNextLine = 1  // landed at the start of the next line
	stepLineEnd  = 2  // landed past the last character of the line
)

// WordForward returns where Vim's "w" lands from (line, col); big selects
// "W", where every run of non-blank characters is one word. With no next
// word the caret rests on the last character, as Vim does.
func WordForward(lines []string, line, col int, big bool) (int, int) {
	b := wordBuf{lines: lines, big: big}
	if len(lines) == 0 {
		return line, col
	}
	start := b.clamp(line, col)
	sclass := b.class(start)
	p, step := b.inc(start)
	if step == stepEOF || (step >= stepNextLine && start.line == len(lines)-1) {
		return start.line, start.col
	}
	if sclass != classBlank {
		// Leave the current word (or punctuation run) behind.
		for b.class(p) == sclass {
			p, _ = b.inc(p)
		}
	}
	for b.class(p) == classBlank {
		if b.isEmptyLine(p) {
			return p.line, p.col
		}
		q, step := b.inc(p)
		if step == stepEOF {
			break
		}
		p = q
	}
	// The caret never rests past the last character of a non-empty line.
	if p.col == len(lines[p.line]) && p.col > 0 {
		p, _ = b.dec(p)
	}
	return p.line, p.col
}

// WordBackward returns where Vim's "b" lands from (line, col); big selects
// "B". An empty line stops the motion, a line of only blanks does not, and
// leading blanks are a word of their own when the buffer starts with them.
func WordBackward(lines []string, line, col int, big bool) (int, int) {
	b := wordBuf{lines: lines, big: big}
	if len(lines) == 0 {
		return line, col
	}
	start := b.clamp(line, col)
	p, step := b.dec(start)
	if step == stepEOF {
		return start.line, start.col
	}
	for b.class(p) == classBlank {
		if b.isEmptyLine(p) {
			return p.line, p.col
		}
		q, step := b.dec(p)
		if step == stepEOF {
			return p.line, p.col
		}
		p = q
	}
	// Back to the start of this word, then forward onto it again.
	wclass := b.class(p)
	for b.class(p) == wclass {
		q, step := b.dec(p)
		if step == stepEOF {
			return p.line, p.col
		}
		p = q
	}
	p, _ = b.inc(p)
	return p.line, p.col
}

type wordPos struct{ line, col int }

type wordBuf struct {
	lines []string
	big   bool
}

func (b wordBuf) clamp(line, col int) wordPos {
	line = min(max(line, 0), len(b.lines)-1)
	return wordPos{line, clampWordCol(b.lines[line], col)}
}

func (b wordBuf) class(p wordPos) int {
	s := b.lines[p.line]
	if p.col >= len(s) {
		return classBlank
	}
	r, _ := utf8.DecodeRuneInString(s[p.col:])
	return runeClass(r, b.big)
}

// isEmptyLine reports whether p sits at the start of a line without
// characters.
func (b wordBuf) isEmptyLine(p wordPos) bool {
	return p.col == 0 && b.lines[p.line] == ""
}

// inc steps forward one character, crossing line breaks.
func (b wordBuf) inc(p wordPos) (wordPos, int) {
	s := b.lines[p.line]
	if p.col < len(s) {
		p.col += clusterLen(s[p.col:])
		if p.col < len(s) {
			return p, stepInLine
		}
		return p, stepLineEnd
	}
	if p.line+1 < len(b.lines) {
		return wordPos{p.line + 1, 0}, stepNextLine
	}
	return p, stepEOF
}

// dec steps backward one character. From the start of a line it lands past
// the last character of the previous line, so the motions see the line
// boundary instead of skipping over it.
func (b wordBuf) dec(p wordPos) (wordPos, int) {
	if p.col > 0 {
		s := b.lines[p.line]
		for p.col > 0 {
			r, size := utf8.DecodeLastRuneInString(s[:p.col])
			p.col -= size
			if !unicode.IsMark(r) {
				break
			}
		}
		return p, stepInLine
	}
	if p.line > 0 {
		return wordPos{p.line - 1, len(b.lines[p.line-1])}, stepNextLine
	}
	return p, stepEOF
}

// clusterLen is the byte length of the character at the start of s: one rune
// plus the combining marks and variation selectors that decorate it. That is
// the cell the pane paints, so the caret never rests inside one.
func clusterLen(s string) int {
	_, n := utf8.DecodeRuneInString(s)
	for n < len(s) {
		r, size := utf8.DecodeRuneInString(s[n:])
		if !unicode.IsMark(r) {
			break
		}
		n += size
	}
	return n
}

func clampWordCol(s string, col int) int {
	col = min(max(col, 0), len(s))
	// A line that begins with a stray continuation byte has no rune start to
	// snap back to; stop at 0 and let the decoder report RuneError there.
	for col > 0 && col < len(s) && !utf8.RuneStart(s[col]) {
		col--
	}
	return col
}

func runeClass(r rune, big bool) int {
	if r == ' ' || r == '\t' || r == 0xa0 {
		return classBlank
	}
	if big {
		// "W" and "B" only care about blank boundaries: every non-blank class
		// folds into one, but the Unicode blanks that part words still do.
		if unicodeClass(r) == classBlank {
			return classBlank
		}
		return classPunct
	}
	if r < 0x100 {
		// Letters, digits, underscore and Latin-1 from 0xC0 up are words.
		if r == '_' || ('0' <= r && r <= '9') || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || 0xc0 <= r {
			return classWord
		}
		return classPunct
	}
	return unicodeClass(r)
}

type classRange struct {
	first, last rune
	class       int
}

// unicodeClasses classifies characters beyond Latin-1 with sorted,
// non-overlapping ranges: 0 is blank, 1 is punctuation, anything higher is a
// keyword class; two different keyword classes still form a word boundary
// (CJK next to Hiragana). Emoji count as punctuation here, which only shows
// when one abuts other symbols.
var unicodeClasses = [...]classRange{
	{0x037e, 0x037e, 1}, // Greek question mark
	{0x0387, 0x0387, 1}, // Greek ano teleia
	{0x055a, 0x055f, 1}, // Armenian punctuation
	{0x0589, 0x0589, 1}, // Armenian full stop
	{0x05be, 0x05be, 1},
	{0x05c0, 0x05c0, 1},
	{0x05c3, 0x05c3, 1},
	{0x05f3, 0x05f4, 1},
	{0x060c, 0x060c, 1},
	{0x061b, 0x061b, 1},
	{0x061f, 0x061f, 1},
	{0x066a, 0x066d, 1},
	{0x06d4, 0x06d4, 1},
	{0x0700, 0x070d, 1}, // Syriac punctuation
	{0x0964, 0x0965, 1},
	{0x0970, 0x0970, 1},
	{0x0df4, 0x0df4, 1},
	{0x0e4f, 0x0e4f, 1},
	{0x0e5a, 0x0e5b, 1},
	{0x0f04, 0x0f12, 1},
	{0x0f3a, 0x0f3d, 1},
	{0x0f85, 0x0f85, 1},
	{0x104a, 0x104f, 1}, // Myanmar punctuation
	{0x10fb, 0x10fb, 1}, // Georgian punctuation
	{0x1361, 0x1368, 1}, // Ethiopic punctuation
	{0x166d, 0x166e, 1}, // Canadian Syl. punctuation
	{0x1680, 0x1680, 0},
	{0x169b, 0x169c, 1},
	{0x16eb, 0x16ed, 1},
	{0x1735, 0x1736, 1},
	{0x17d4, 0x17dc, 1}, // Khmer punctuation
	{0x1800, 0x180a, 1}, // Mongolian punctuation
	{0x2000, 0x200b, 0}, // spaces
	{0x200c, 0x2027, 1}, // punctuation and symbols
	{0x2028, 0x2029, 0},
	{0x202a, 0x202e, 1}, // punctuation and symbols
	{0x202f, 0x202f, 0},
	{0x2030, 0x205e, 1}, // punctuation and symbols
	{0x205f, 0x205f, 0},
	{0x2060, 0x206f, 1}, // punctuation and symbols
	{0x2070, 0x207f, 0x2070},
	{0x2080, 0x2094, 0x2080},
	{0x20a0, 0x27ff, 1}, // all kinds of symbols
	{0x2800, 0x28ff, 0x2800},
	{0x2900, 0x2998, 1}, // arrows, brackets, etc.
	{0x29d8, 0x29db, 1},
	{0x29fc, 0x29fd, 1},
	{0x2e00, 0x2e7f, 1}, // supplemental punctuation
	{0x3000, 0x3000, 0}, // ideographic space
	{0x3001, 0x3020, 1}, // ideographic punctuation
	{0x3030, 0x3030, 1},
	{0x303d, 0x303d, 1},
	{0x3040, 0x309f, 0x3040}, // Hiragana
	{0x30a0, 0x30ff, 0x30a0}, // Katakana
	{0x3300, 0x9fff, 0x4e00}, // CJK Ideographs
	{0xac00, 0xd7a3, 0xac00}, // Hangul Syllables
	{0xf900, 0xfaff, 0x4e00}, // CJK Ideographs
	{0xfd3e, 0xfd3f, 1},
	{0xfe30, 0xfe6b, 1},   // punctuation forms
	{0xff00, 0xff0f, 1},   // half/fullwidth ASCII
	{0xff1a, 0xff20, 1},   // half/fullwidth ASCII
	{0xff3b, 0xff40, 1},   // half/fullwidth ASCII
	{0xff5b, 0xff65, 1},   // half/fullwidth ASCII
	{0x1d000, 0x1d24f, 1}, // Musical notation
	{0x1d400, 0x1d7ff, 1}, // Mathematical Alphanumeric Symbols
	{0x1f000, 0x1f2ff, 1}, // Game pieces; enclosed characters
	{0x1f300, 0x1f9ff, 1}, // Many symbol blocks
	{0x20000, 0x2a6df, 0x4e00},
	{0x2a700, 0x2b73f, 0x4e00},
	{0x2b740, 0x2b81f, 0x4e00},
	{0x2f800, 0x2fa1f, 0x4e00},
}

func unicodeClass(r rune) int {
	i := sort.Search(len(unicodeClasses), func(i int) bool { return unicodeClasses[i].last >= r })
	if i < len(unicodeClasses) && unicodeClasses[i].first <= r {
		return unicodeClasses[i].class
	}
	// Most other characters are word characters.
	return classWord
}
