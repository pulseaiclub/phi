package lsp

import (
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Position encodings are the classic source of off-by-N bugs in LSP clients:
// Go counts bytes, the protocol defaults to UTF-16 units, and some servers
// negotiate UTF-8 or UTF-32. "héllo → wörld" mixes 1-, 2- and 3-byte runes.
func TestToWireEncodings(t *testing.T) {
	t.Parallel()
	const line = "héllo → wörld"
	tests := []struct {
		encoding string
		byteCol  int
		wantChar int
	}{
		// Column at the start of "wörld": bytes count é and → as 2+3, units
		// count each rune once (no surrogates in this line).
		{"utf-8", 11, 11},
		{"utf-16", 11, 8},
		{"utf-32", 11, 8},
	}
	for _, tt := range tests {
		got := toWire(line, 1, tt.byteCol, tt.encoding)
		assert.Equal(t, 0, got.Line, "%s: lines are 0-based on the wire", tt.encoding)
		assert.Equal(
			t,
			tt.wantChar,
			got.Character,
			"%s: byte column %d maps to %d units",
			tt.encoding,
			tt.byteCol,
			tt.wantChar,
		)
	}
}

// Astral runes (emoji) cost two UTF-16 units but one rune everywhere else.
func TestToWireUTF16Surrogates(t *testing.T) {
	t.Parallel()
	const line = "🎉x"
	assert.Equal(t, 0, toWire(line, 1, 0, "utf-16").Character)
	assert.Equal(t, 2, toWire(line, 1, 4, "utf-16").Character, "the emoji alone costs a surrogate pair")
	assert.Equal(t, 3, toWire(line, 1, 5, "utf-16").Character, "x adds one more unit")
	assert.Equal(t, 1, toWire(line, 1, 4, "utf-32").Character, "utf-32 counts one rune")
	assert.Equal(t, 4, toWire(line, 1, 4, "utf-8").Character, "utf-8 counts bytes")
}

func TestToWireClamps(t *testing.T) {
	t.Parallel()
	got := toWire("abc", 1, 99, "utf-8")
	assert.Equal(t, 3, got.Character, "columns past the line clamp to the end")
	assert.Equal(t, 0, toWire("abc", 1, -1, "utf-8").Character, "negative columns clamp to the start")
}

// Round-tripping through the negotiated encoding must land on the same byte
// for every rune-boundary offset. Mid-rune offsets have no representation in
// unit-based encodings, so they shift forward to the next boundary — skip
// them here rather than asserting the impossible.
func TestFromWireRoundTrip(t *testing.T) {
	t.Parallel()
	const line = "héllo → wörld"
	for _, encoding := range []string{"utf-8", "utf-16", "utf-32", "utf-12345"} {
		for byteCol := 0; byteCol <= len(line); byteCol++ {
			if byteCol < len(line) && !utf8.RuneStart(line[byteCol]) {
				continue
			}
			wire := toWire(line, 3, byteCol, encoding)
			got := fromWire(line, wire, encoding)
			assert.Equal(t, Position{Line: 3, Column: byteCol + 1}, got,
				"round trip at byte %d failed for %s", byteCol, encoding)
		}
	}
}

func TestFromWireClamps(t *testing.T) {
	t.Parallel()
	got := fromWire("abc", wirePosition{Line: 0, Character: 99}, "utf-8")
	assert.Equal(t, Position{Line: 1, Column: 4}, got, "units past the line clamp to its length")

	got = fromWire("abc", wirePosition{Line: 7, Character: 1}, "utf-8")
	assert.Equal(t, Position{Line: 8, Column: 2}, got, "lines past the end stay 1-based with the unit as column")

	got = fromWire("abc", wirePosition{Line: 0, Character: 0}, "utf-16")
	assert.Equal(t, Position{Line: 1, Column: 1}, got, "position zero is column 1 for phi callers")
}

func TestUTF16ToByte(t *testing.T) {
	t.Parallel()
	tests := []struct {
		line string
		u16  int
		want int
	}{
		{"abc", 0, 0},
		{"abc", 2, 2},
		{"abc", 99, 3},  // past the end clamps
		{"héllo", 2, 3}, // é is two bytes
		{"→x", 1, 3},    // → is three bytes, one UTF-16 unit
		{"🎉x", 2, 4},    // emoji is a surrogate pair: two units, four bytes
		{"🎉x", 3, 5},
		{"", 5, 0},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, utf16ToByte(tt.line, tt.u16), "utf16ToByte(%q, %d)", tt.line, tt.u16)
	}
}

func TestUTF32ToByte(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 0, utf32ToByte("héllo", 0))
	assert.Equal(t, 1, utf32ToByte("héllo", 1), "one code point is one unit regardless of byte width")
	assert.Equal(t, 3, utf32ToByte("héllo", 2), "é costs one unit, two bytes")
	assert.Equal(t, 4, utf32ToByte("🎉x", 1), "an astral rune is one unit, four bytes")
	assert.Equal(t, 5, utf32ToByte("🎉x", 2))
	assert.Equal(t, 3, utf32ToByte("abc", 99), "units past the line clamp")
}

func TestOffsetToWire(t *testing.T) {
	t.Parallel()
	const text = "one\ntwo\nthree"
	assert.Equal(t, wirePosition{Line: 0, Character: 1}, offsetToWire(text, 1, "utf-8"), "byte 1 is line 0 col 1")
	assert.Equal(t, wirePosition{Line: 1, Character: 2}, offsetToWire(text, 6, "utf-8"), "byte 6 is line 1 col 2")
	assert.Equal(t, wirePosition{Line: 2, Character: 0}, offsetToWire(text, 8, "utf-16"), "byte 8 starts line 2")
	assert.Equal(t, wirePosition{Line: 2, Character: 1}, offsetToWire(text, 9, "utf-16"), "the encoding rides along")
}

func TestDiffRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name               string
		oldText, newText   string
		wantStart, wantEnd int
		wantRepl           string
		wantOK             bool
	}{
		{"insert", "ab", "axb", 1, 1, "x", true},
		{"delete", "axb", "ab", 1, 2, "", true},
		{"replace", "abc", "axc", 1, 2, "x", true},
		{"append", "ab", "abz", 2, 2, "z", true},
		{"truncate", "abz", "ab", 2, 3, "", true},
		{"identical", "ab", "ab", 0, 0, "", false},
		{"multibyte insert", "héllo", "hélló", 5, 6, "ó", true},
		{"multibyte replace", "🎉x", "💥x", 0, 4, "💥", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start, end, repl, ok := diffRange(tt.oldText, tt.newText)
			assert.Equal(t, tt.wantOK, ok)
			if ok {
				assert.Equal(t, tt.wantStart, start, "start")
				assert.Equal(t, tt.wantEnd, end, "end")
				assert.Equal(t, tt.wantRepl, repl, "replacement")
			}
		})
	}
}

func TestBuildIncrementalChange(t *testing.T) {
	t.Parallel()
	change, ok := buildIncrementalChange("one\ntwo\n", "one\nTWO\n", "utf-8")
	require.True(t, ok, "a plain text edit is expressible as a range")
	assert.Equal(t, wirePosition{Line: 1, Character: 0}, change.Range.Start, "the range anchors on line 2")
	assert.Equal(t, wirePosition{Line: 1, Character: 3}, change.Range.End)
	assert.Equal(t, "TWO", change.Text)

	_, ok = buildIncrementalChange("a\rb\r\n", "a\rb\r\nx", "utf-16")
	assert.False(t, ok, "\\r anywhere forces a full-text fallback: servers disagree on line endings")
}

func TestFromWireUnresolved(t *testing.T) {
	t.Parallel()
	got := fromWireUnresolved(wirePosition{Line: 9, Character: 4})
	assert.Equal(t, Position{Line: 10, Column: 5}, got, "async positions shift to 1-based without line text")
}
