package pane

import (
	"cmp"
	"context"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"
)

// This file is the seam between the viewer and code intelligence. The pane
// owns the whole query lifecycle: it calls the injected CodeNav on a
// goroutine and picks the answer up from a single-slot inbox on the next UI
// frame. The editor only supplies the implementation; no messages cross it.

// navTimeout bounds one definition/references query. A cold server pays its
// whole handshake inside this budget; past it the viewer toasts the failure
// instead of leaving the status row pending forever.
const navTimeout = 30 * time.Second

// CodeNav answers code-intelligence questions for the viewer. Queries run off
// the UI goroutine, so implementations must be safe for concurrent use. A nil
// CodeNav keeps the pane readable but reports navigation as unavailable.
type CodeNav interface {
	Definition(ctx context.Context, path string, pos Pos) ([]Site, error)
	References(ctx context.Context, path string, pos Pos) ([]Site, error)
}

// NavKind tells a navigation request which direction to resolve.
type NavKind uint8

const (
	// NavNone is the idle state: no query in flight.
	NavNone NavKind = iota
	NavDefinition
	NavReferences
)

// label is the lowercase noun for status rows and toasts.
func (k NavKind) label() string {
	switch k {
	case NavDefinition:
		return "definition"
	case NavReferences:
		return "references"
	default:
		return "navigation"
	}
}

// title is the picker heading for a result list.
func (k NavKind) title() string {
	switch k {
	case NavDefinition:
		return "Definitions"
	case NavReferences:
		return "References"
	default:
		return "Sites"
	}
}

// emptyMessage is the toast when a query answered with nothing.
func (k NavKind) emptyMessage() string {
	if k == NavReferences {
		return "no references found"
	}
	return "no " + k.label() + " found"
}

// Pos is a 1-based position in a file: Line counts lines from 1, Col counts
// UTF-8 bytes within the line from 1.
type Pos struct {
	Line int
	Col  int
}

// Site is one navigation answer: a file and a 1-based position inside it.
type Site struct {
	Path string
	Line int
	Col  int
}

// NavRequest is one query in flight. The token stamps it so stale answers can
// be recognized and dropped.
type NavRequest struct {
	Kind  NavKind
	Token uint64
	Path  string // absolute path of the file the query runs against
	Pos   Pos    // 1-based position, snapped onto the symbol under the caret
}

// NavResult is the answer to a NavRequest as it travels from the query
// goroutine into the pane's inbox.
type NavResult struct {
	Kind  NavKind
	Token uint64
	Sites []Site
	Err   error
}

// runNav runs one navigation query off the UI goroutine and parks the answer
// in the inbox. Superseded queries need no cancelation: the pane recognizes
// their answers as stale by token and drops them.
func (p *Code) runNav(req NavRequest) {
	ctx, cancel := context.WithTimeout(context.Background(), navTimeout)
	defer cancel()
	res := NavResult{Kind: req.Kind, Token: req.Token}
	switch req.Kind {
	case NavDefinition:
		res.Sites, res.Err = p.nav.Definition(ctx, req.Path, req.Pos)
	case NavReferences:
		res.Sites, res.Err = p.nav.References(ctx, req.Path, req.Pos)
	default:
		res.Err = context.Canceled // unreachable kind: fail closed, silently
	}

	p.navMu.Lock()
	p.navInbox = append(p.navInbox, res)
	p.navMu.Unlock()
}

// drainNav applies the answers the query goroutine parked in the inbox. Handle
// and Draw both call it: everything here runs on the UI goroutine, and the
// 60fps repaint delivers a landed answer within one frame. A slow stale query
// must not swallow a fresh one, so answers queue instead of overwriting.
func (p *Code) drainNav() {
	p.navMu.Lock()
	if len(p.navInbox) == 0 {
		p.navMu.Unlock()
		return
	}
	inbox := p.navInbox
	p.navInbox = nil
	p.navMu.Unlock()
	for _, res := range inbox {
		p.ApplyNav(res)
	}
}

// wordSpan returns the [start, end) byte span of the identifier under a caret.
// A caret parked just past a word (after $ or End) still counts as "on" it —
// the symbol to the left is tried before giving up. ok=false when neither
// byte sits on an identifier character.
func wordSpan(line string, col int) (start, end int, ok bool) {
	if col > len(line) {
		col = len(line)
	}
	if !isWordByte(line, col) {
		if col == 0 || !isWordByte(line, col-1) {
			return 0, 0, false
		}
		col--
	}
	start = col
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:start])
		if !isWordRune(r) {
			break
		}
		start -= size
	}
	end = col
	for end < len(line) {
		r, size := utf8.DecodeRuneInString(line[end:])
		if !isWordRune(r) {
			break
		}
		end += size
	}
	return start, end, true
}

// isWordByte reports whether the rune at byte offset i is an identifier
// character. Letters, digits and underscore cover the identifier syntax of
// every language a language server is likely to answer for.
func isWordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return isWordRune(r)
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// sortSites orders sites by file, then position, and drops the duplicates some
// servers emit. The order is what a result list shows, so it must be stable
// across repeated queries.
func sortSites(sites []Site) []Site {
	slices.SortFunc(sites, func(a, b Site) int {
		return cmp.Or(
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Col, b.Col),
		)
	})
	return slices.Compact(sites)
}
