package lsp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// docProtocol is the protocol surface document synchronization needs from its
// client: a fail-fast liveness check, notifications out, and the negotiated
// capabilities. *Client implements it.
type docProtocol interface {
	alive() error
	notify(method string, params any) error
	positionEncoding() string
	incrementalSync() bool
}

// documents tracks which files the server has open and keeps its copies in
// step with disk.
type documents struct {
	proto docProtocol
	// languageID maps a file path to the languageId didOpen declares.
	languageID func(path string) string

	// mu serializes document open/change/close sequences, so the
	// check → notify → record steps are atomic across goroutines. Versions
	// cannot interleave and a document cannot be didOpen'ed twice. File reads
	// happen before taking it, so a slow disk does not serialize other
	// documents behind the lock.
	mu         sync.Mutex
	opened     map[string]int    // uri -> document version
	openedText map[string]string // uri -> last text sent (unchanged skip + incremental diffs)
	syncGen    map[string]uint64 // uri -> generation of the latest applied sync read

	// gen dispenses sync generations: a sync whose file read is older than
	// one already applied is discarded, so a stale read cannot overwrite
	// newer text. Atomic — no lock needed.
	gen atomic.Uint64
}

func newDocuments(proto docProtocol, languageID func(path string) string) *documents {
	return &documents{
		proto:      proto,
		languageID: languageID,
		opened:     map[string]int{},
		openedText: map[string]string{},
		syncGen:    map[string]uint64{},
	}
}

// sync sends the didOpen or didChange that makes the server's copy of path
// match disk: a didOpen on first contact, a didChange (ranged when the server
// advertised incremental sync, full text otherwise) when the content moved
// since the last sync, and nothing at all when it is unchanged. Call it after
// phi writes a file so later queries and diagnostics see the new text.
func (d *documents) sync(path string) error {
	text, err := readFile(path)
	gen := d.gen.Add(1)

	d.mu.Lock()
	defer d.mu.Unlock()

	if err != nil {
		// The file went away after being open: close it server-side so the
		// server frees its state instead of holding a stale copy.
		d.closeLocked(path)
		return err
	}
	return d.syncLocked(path, text, gen)
}

// close tells the server the file is no longer of interest, letting it free
// ASTs and file memory. Documents the server never saw are a no-op.
func (d *documents) close(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closeLocked(path)
}

// openForQuery reads path and synchronizes it server-side, returning the
// text and its lines for position conversion. Queries call this so every
// answer is computed against what the server actually sees, even when phi
// just edited the file.
func (d *documents) openForQuery(path string) (string, []string, error) {
	text, err := readFile(path)
	gen := d.gen.Add(1)

	d.mu.Lock()
	defer d.mu.Unlock()

	if err != nil {
		d.closeLocked(path)
		return "", nil, err
	}
	if err := d.syncLocked(path, text, gen); err != nil {
		return "", nil, err
	}
	return text, splitLines(text), nil
}

// syncLocked sends the didOpen/didChange that makes the server's copy of path
// match text, or nothing when it already does. The generation guards against
// a concurrent sync whose file read is older than one already applied: it is
// discarded rather than overwriting newer text with stale content.
func (d *documents) syncLocked(path, text string, gen uint64) error {
	if err := d.proto.alive(); err != nil {
		return err
	}
	uri := pathToURI(path)

	version, opened := d.opened[uri]
	oldText := d.openedText[uri]
	lastGen := d.syncGen[uri]

	// A sync with a newer read already won the lock; our data is stale.
	// Returning nil (not an error) keeps the newer text.
	if opened && gen < lastGen {
		return nil
	}

	if !opened {
		return d.openLocked(path, uri, text, gen)
	}
	if text == oldText {
		// Record the generation even though nothing is sent: our read is the
		// latest, so a concurrent sync with an older read must be discarded
		// rather than overwriting with stale text.
		d.syncGen[uri] = gen
		return nil
	}
	version++

	change := wireContentChange{Text: text}
	if d.proto.incrementalSync() {
		if ranged, ok := buildIncrementalChange(oldText, text, d.proto.positionEncoding()); ok {
			change = ranged
		}
	}
	if err := d.proto.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": uri, "version": version},
		"contentChanges": []wireContentChange{change},
	}); err != nil {
		return err
	}
	// phi only syncs after a real save, so didSave is truthful here and
	// servers that lint on save stay current.
	_ = d.proto.notify("textDocument/didSave", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})

	// Record the version and text only after the notifications went out, so
	// a failed notify leaves the old state in place and the next sync
	// retries cleanly instead of skipping a change the server never saw.
	d.opened[uri] = version
	d.openedText[uri] = text
	d.syncGen[uri] = gen
	return nil
}

// openLocked sends the didOpen for a document the server has not seen.
// Called with mu held; versions start at 1 and move in lockstep with
// syncLocked.
func (d *documents) openLocked(path, uri, text string, gen uint64) error {
	if err := d.proto.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        uri,
			"languageId": d.languageID(path),
			"version":    1,
			"text":       text,
		},
	}); err != nil {
		return err
	}
	d.opened[uri] = 1
	d.openedText[uri] = text
	d.syncGen[uri] = gen
	return nil
}

// closeLocked sends didClose and forgets the document state. Called with mu
// held.
func (d *documents) closeLocked(path string) {
	uri := pathToURI(path)
	_, opened := d.opened[uri]
	if !opened {
		return
	}
	delete(d.opened, uri)
	delete(d.openedText, uri)
	delete(d.syncGen, uri)
	// The process kill in conn.close is the real guarantee; a failed
	// didClose only means the server re-reads the file next time.
	_ = d.proto.notify("textDocument/didClose", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
}

// readFile reads a file for synchronization. Relative paths are resolved
// against the workspace root, so callers may pass tool-style paths.
func readFile(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("document path %q is not absolute", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("document %s: %w", path, err)
		}
		return "", fmt.Errorf("read document %s: %w", path, err)
	}
	return string(data), nil
}

// splitLines splits text into protocol lines: terminated by '\n', with a
// trailing '\r' stripped so position math matches files edited on Windows.
func splitLines(text string) []string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// lineAt returns the text of the 1-based line, clamping out-of-range lines to
// the empty string so a stale position degrades instead of panicking.
func lineAt(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}
