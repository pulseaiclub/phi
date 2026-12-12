// Package codesearch is the literal query engine behind the viewer panes'
// Vim-style search: a / prompt, hit-wise n/N navigation, smartcase folding,
// and an incremental match set that only shrinks as the query grows.
package codesearch

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hit is one query match: a line index and the byte column the query starts at.
type Hit struct {
	Line int
	Col  int
}

// Engine answers literal queries over one fixed document. The document is
// constructor state: a new file means a new Engine, never a mutation, so the
// match set can never answer a stale document. Update is a computation, not
// configuration — call it on every keystroke.
type Engine struct {
	lines   []string
	lowered []string // memoized ToLower of lines; built by the first folded query

	query    string // the query the match set currently answers
	loweredQ string
	fold     bool   // smartcase verdict: lowercase queries fold, uppercase unfolds
	matches  []Hit  // line-ordered hits of query
	prev     string // the typed query matches answered before this Update
}

// New builds an engine over document lines. A nil or empty document simply
// never matches.
func New(lines []string) *Engine {
	return &Engine{lines: lines}
}

// Update recomputes the match set for query. Appending to the query the
// current set already answers can only shrink it — every new hit contains the
// old query as typed — so only the lines already matched are retested. The
// check is on the typed query, not its lowering: "A" and "a" share one, and
// reusing across that rewrite would flip the case policy on a stale set.
// Anything else (backspace, a new prompt, a rewritten query) rescans the
// document. Folding follows smartcase: an uppercase rune demands exact case,
// and an exact-case query never pays for the lowercase copy.
func (e *Engine) Update(query string) {
	lq := strings.ToLower(query)
	e.fold = lq == query
	if query == "" {
		// No query, no verdict: Folded must not claim a case policy for "".
		e.query, e.loweredQ, e.prev, e.matches, e.fold = "", "", "", nil, false
		return
	}
	if e.prev != "" && len(query) > len(e.prev) && strings.HasPrefix(query, e.prev) && len(e.matches) > 0 {
		kept := e.matches[:0]
		last := -1
		for _, m := range e.matches {
			// Hits share their line, and the hits of a surviving line are
			// rebuilt whole — a grown query can also change how many hits one
			// line holds — so each line is rebuilt once, in set order.
			if m.Line == last {
				continue
			}
			last = m.Line
			for _, r := range e.rangesIn(m.Line, query, lq) {
				kept = append(kept, Hit{Line: m.Line, Col: r[0]})
			}
		}
		e.matches = kept
	} else {
		if e.fold {
			e.ensureLowered()
		}
		e.matches = e.matches[:0]
		for i := range e.lines {
			for _, r := range e.rangesIn(i, query, lq) {
				e.matches = append(e.matches, Hit{Line: i, Col: r[0]})
			}
		}
	}
	e.query, e.loweredQ, e.prev = query, lq, query
}

// ensureLowered builds the lowercase copy folded scans run against. One pass
// per document beats a ToLower per line per keystroke: on an 8 MiB file the
// first keystroke pays ~9 ms once and the ones after it scan in ~1 ms.
func (e *Engine) ensureLowered() {
	if e.lowered != nil {
		return
	}
	e.lowered = make([]string, len(e.lines))
	for i, line := range e.lines {
		e.lowered[i] = strings.ToLower(line)
	}
}

// rangesIn is every occurrence of query on line i as byte ranges of the
// line itself. Folded scans read the memoized lowercase copy for the lowered
// needle; exact-case scans read the line for the query as typed.
func (e *Engine) rangesIn(i int, query, lq string) [][2]int {
	if !e.fold {
		return rangesIn(e.lines[i], query)
	}
	rs := rangesIn(e.lowered[i], lq)
	if len(e.lowered[i]) == len(e.lines[i]) {
		return rs // lowering kept the bytes: the offsets already fit
	}
	return remap(e.lines[i], rs)
}

// Hits is the live match set, ordered by line.
func (e *Engine) Hits() []Hit { return e.matches }

// Folded reports whether the live query matches case-insensitively.
func (e *Engine) Folded() bool { return e.fold }

// AtOrAfter is the first hit on or below line, wrapping to the file's first
// hit when the query only matches above it. It anchors the jump a growing
// query makes: narrowing must not walk the caret down the file.
func (e *Engine) AtOrAfter(line int) (Hit, bool) {
	for _, m := range e.matches {
		if m.Line >= line {
			return m, true
		}
	}
	if len(e.matches) > 0 {
		return e.matches[0], true
	}
	return Hit{}, false
}

// After is the first hit strictly past pos, wrapping to the first hit: what n
// does, hit-wise, so two hits on one line are two steps apart.
func (e *Engine) After(pos Hit) (Hit, bool) {
	for _, m := range e.matches {
		if m.Line > pos.Line || (m.Line == pos.Line && m.Col > pos.Col) {
			return m, true
		}
	}
	if len(e.matches) > 0 {
		return e.matches[0], true
	}
	return Hit{}, false
}

// Before is the last hit strictly before pos, wrapping to the last hit: what
// N does, hit-wise.
func (e *Engine) Before(pos Hit) (Hit, bool) {
	for _, m := range slices.Backward(e.matches) {
		if m.Line < pos.Line || (m.Line == pos.Line && m.Col < pos.Col) {
			return m, true
		}
	}
	if len(e.matches) > 0 {
		return e.matches[len(e.matches)-1], true
	}
	return Hit{}, false
}

// Ranges is where query sits in line as non-overlapping byte ranges of line,
// left to right. Folded scans use the same ToLower primitive the match set is
// built from, so a painted hit is exactly one the match set promised.
func Ranges(line, query string, fold bool) [][2]int {
	if query == "" {
		return nil
	}
	hay, needle := line, query
	if fold {
		hay, needle = strings.ToLower(line), strings.ToLower(query)
	}
	rs := rangesIn(hay, needle)
	if fold && len(hay) != len(line) {
		rs = remap(line, rs)
	}
	return rs
}

// remap translates byte ranges found in a lowered line back onto orig. ToLower
// maps one rune to one rune, but the UTF-8 byte lengths can differ (İ -> i,
// U+212A K -> k), so a lowered offset names a different original spot. Ranges
// sit on lowered rune boundaries — a match starts at a rune start and
// consumes whole runes — so the original is walked in lockstep with the same
// ToLower primitive and every boundary falls out at a rune start.
func remap(orig string, rs [][2]int) [][2]int {
	if len(rs) == 0 {
		return rs
	}
	out := make([][2]int, len(rs))
	j := 0
	o := 0 // lowered bytes consumed before the current rune
	for i, r := range orig {
		if j >= len(rs) {
			break
		}
		lr := unicode.ToLower(r)
		if rs[j][1] == o { // close before opening: adjacent matches share a rune
			out[j][1] = i
			j++
		}
		if j < len(rs) && rs[j][0] == o {
			out[j][0] = i
		}
		o += utf8.RuneLen(lr)
	}
	if j < len(rs) {
		out[j][1] = len(orig) // a range ending at the lowered tail ends here too
	}
	return out
}

// rangesIn is every non-overlapping occurrence of needle in hay, byte offsets
// into hay.
func rangesIn(hay, needle string) [][2]int {
	var out [][2]int
	for i := 0; ; {
		j := strings.Index(hay[i:], needle)
		if j < 0 {
			return out
		}
		s := i + j
		out = append(out, [2]int{s, s + len(needle)})
		i = s + len(needle)
	}
}
