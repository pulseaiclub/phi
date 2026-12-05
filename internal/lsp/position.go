package lsp

import (
	"strings"
	"unicode/utf8"
)

// This file converts between the positions phi uses (1-based lines, 1-based
// UTF-8 byte columns) and the positions the protocol uses (0-based lines,
// character offsets in the negotiated encoding). The encoding matters because
// Go counts bytes, most servers count UTF-16 code units, and a one-off here
// silently corrupts every navigation answer on non-ASCII code.

// Position is a 1-based position in a file: Line counts lines from 1, Column
// counts UTF-8 bytes within the line from 1. Byte columns match what grep-
// style tools report and round-trip through the client losslessly.
type Position struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// Range spans Position start (inclusive) to end (exclusive).
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// toWire converts a 1-based line and 0-based byte column into a protocol
// position in the negotiated encoding. Offsets past the line clamp so a stale
// caller position degrades to end-of-line instead of panicking the server.
func toWire(lineText string, line, byteCol int, encoding string) wirePosition {
	if byteCol < 0 {
		byteCol = 0
	}
	if byteCol > len(lineText) {
		byteCol = len(lineText)
	}
	prefix := lineText[:byteCol]
	var ch int
	switch encoding {
	case "utf-8":
		ch = byteCol
	case "utf-32":
		ch = utf8.RuneCountInString(prefix)
	default:
		// Count UTF-16 code units without allocating: one unit per rune, plus
		// one more for astral runes (surrogate pairs). Ranging over the string
		// yields the same runes []rune(prefix) would — including U+FFFD per
		// invalid byte — so this matches utf16.Encode exactly.
		for _, r := range prefix {
			if r >= 0x10000 {
				ch += 2
			} else {
				ch++
			}
		}
	}
	return wirePosition{Line: line - 1, Character: ch}
}

// fromWire converts a protocol position into a 1-based line and byte column
// against lineText. Out-of-range positions clamp to the line ends.
func fromWire(lineText string, p wirePosition, encoding string) Position {
	line := p.Line + 1
	if p.Character <= 0 {
		return Position{Line: line, Column: 1}
	}
	var byteCol int
	switch encoding {
	case "utf-8":
		byteCol = p.Character
	case "utf-32":
		byteCol = utf32ToByte(lineText, p.Character)
	default:
		byteCol = utf16ToByte(lineText, p.Character)
	}
	if byteCol > len(lineText) {
		byteCol = len(lineText)
	}
	return Position{Line: line, Column: byteCol + 1}
}

// fromWireUnresolved converts a protocol position when the line text is not
// available (async diagnostics). The character unit stays in the server's
// negotiated encoding rather than being misconverted against a guessed line.
func fromWireUnresolved(p wirePosition) Position {
	return Position{Line: p.Line + 1, Column: p.Character + 1}
}

// offsetToWire converts a byte offset in text into a protocol position in the
// negotiated encoding. The caller guarantees a rune-boundary offset and no
// '\r' in text (both ensured by the incremental-change builder).
func offsetToWire(text string, off int, encoding string) wirePosition {
	line := 1
	lineStart := 0
	for i := range off {
		if text[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	lineEnd := len(text)
	if i := strings.IndexByte(text[lineStart:], '\n'); i >= 0 {
		lineEnd = lineStart + i
	}
	return toWire(text[lineStart:lineEnd], line, off-lineStart, encoding)
}

// wireRangeToRange converts a wire range against the target file's lines.
func wireRangeToRange(lines []string, r wireRange, encoding string) Range {
	return Range{
		Start: fromWire(lineAt(lines, r.Start.Line+1), r.Start, encoding),
		End:   fromWire(lineAt(lines, r.End.Line+1), r.End, encoding),
	}
}

// utf16ToByte converts a column measured in UTF-16 code units into a byte
// offset into the same line. An astral rune (>= U+10000) costs a surrogate
// pair, so it consumes two units. Units past the line clamp to its length.
func utf16ToByte(line string, u16 int) int {
	if u16 <= 0 {
		return 0
	}
	units, bytes := 0, 0
	for _, r := range line {
		if units >= u16 {
			break
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		bytes += utf8.RuneLen(r)
	}
	if bytes > len(line) {
		return len(line)
	}
	return bytes
}

// utf32ToByte converts a column measured in code points into a byte offset
// into the same line: one unit per rune, whatever its width.
func utf32ToByte(line string, u32 int) int {
	if u32 <= 0 {
		return 0
	}
	units, bytes := 0, 0
	for _, r := range line {
		if units >= u32 {
			break
		}
		units++
		bytes += utf8.RuneLen(r)
	}
	if bytes > len(line) {
		return len(line)
	}
	return bytes
}

// diffRange finds the smallest single byte range [start, end) in oldText
// that, replaced by repl, yields newText. Boundaries sit on UTF-8 rune edges
// so the position conversion cannot split a character. ok=false when the
// texts are identical (callers skip those before calling).
func diffRange(oldText, newText string) (start, end int, repl string, ok bool) {
	// Common prefix, in bytes.
	p := 0
	for p < len(oldText) && p < len(newText) && oldText[p] == newText[p] {
		p++
	}
	// Back up to a rune boundary: a shared partial rune must be replaced
	// whole on both sides, never split down the middle.
	for p > 0 && p < len(oldText) && !utf8.RuneStart(oldText[p]) {
		p--
	}
	// Common suffix, in bytes, not overlapping the prefix.
	s := 0
	for s < len(oldText)-p && s < len(newText)-p &&
		oldText[len(oldText)-1-s] == newText[len(newText)-1-s] {
		s++
	}
	// Same backup for the suffix cut: shrink the shared suffix until the cut
	// sits on a rune boundary (or vanishes).
	for s > 0 && len(oldText)-s > p && !utf8.RuneStart(oldText[len(oldText)-s]) {
		s--
	}
	if p == len(oldText) && p == len(newText) {
		return 0, 0, "", false
	}
	return p, len(oldText) - s, newText[p : len(newText)-s], true
}

// buildIncrementalChange turns oldText into newText as a single ranged
// content change for a server that advertised incremental sync. ok=false when
// the change cannot be expressed safely as a range, in which case the caller
// sends the full text.
//
// Safety rules: positions are computed on '\n'-split lines, change boundaries
// are backed up to UTF-8 rune edges so no character is split, and any '\r' in
// either text forces a full-text fallback — servers disagree on whether '\r'
// belongs to the line, and a one-off position there would corrupt the
// server's copy of the document.
func buildIncrementalChange(oldText, newText, encoding string) (change wireContentChange, ok bool) {
	if strings.IndexByte(oldText, '\r') >= 0 || strings.IndexByte(newText, '\r') >= 0 {
		return wireContentChange{}, false
	}
	start, end, repl, ok := diffRange(oldText, newText)
	if !ok {
		return wireContentChange{}, false
	}
	return wireContentChange{
		Range: &wireRange{
			Start: offsetToWire(oldText, start, encoding),
			End:   offsetToWire(oldText, end, encoding),
		},
		Text: repl,
	}, true
}
