package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// decodeParams unmarshals a recorded notification's params.
func decodeParams(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var p map[string]any
	require.NoError(t, json.Unmarshal(raw, &p))
	return p
}

// quiesce pins the fake server to a processed-everything point: when the
// round-trip returns, every earlier frame was recorded, so quiet-checks
// cannot race with frames still sitting in the pipe.
func quiesce(t *testing.T, c *Client) {
	t.Helper()
	require.NoError(t, c.conn.call(t.Context(), "sync/point", nil, nil))
}

// offsetOf converts a phi Position into a byte offset in text.
func offsetOf(text string, p Position) int {
	lines := splitLines(text)
	off := 0
	for i := 1; i < p.Line && i <= len(lines); i++ {
		off += len(lines[i-1]) + 1
	}
	return off + p.Column - 1
}

// noNotification fails the test when the server recorded anything new.
func noNotification(t *testing.T, fs *fakeServer) {
	t.Helper()
	select {
	case note := <-fs.notesCh:
		t.Fatalf("expected silence, got %s", note.Method)
	default:
	}
}

func TestSyncDocumentOpensOnce(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)

	require.NoError(t, c.SyncDocument(path))
	params := decodeParams(t, fs.waitNotify(t, "textDocument/didOpen"))
	doc := params["textDocument"].(map[string]any)
	assert.Equal(t, 1.0, doc["version"], "documents open at version 1")
	assert.Equal(t, "go", doc["languageId"])
	assert.Contains(t, doc["text"], "func Foo()")

	// A second sync with unchanged content sends nothing further.
	require.NoError(t, c.SyncDocument(path))
	quiesce(t, c)
	noNotification(t, fs)

	// Closing forgets the document; syncing afterwards re-opens it.
	c.CloseDocument(path)
	assert.NotNil(t, fs.waitNotify(t, "textDocument/didClose"))
	c.docs.mu.Lock()
	_, stillOpen := c.docs.opened[pathToURI(path)]
	c.docs.mu.Unlock()
	assert.False(t, stillOpen, "closed documents leave the opened set")

	require.NoError(t, c.SyncDocument(path))
	assert.NotNil(t, fs.waitNotify(t, "textDocument/didOpen"), "a closed document re-opens on the next sync")
}

func TestSyncDocumentSendsRangedChangeWhenIncremental(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil) // fake advertises textDocumentSync 2
	path := writeTestDoc(t)
	require.NoError(t, c.SyncDocument(path))
	fs.waitNotify(t, "textDocument/didOpen")

	// A single-spot edit so the minimal range carries exactly the replacement.
	const edited = "package main\n\nfunc Foo() int { return 1 }\n\nfunc main() {\n\tFoo()\n}\n"
	require.NoError(t, os.WriteFile(path, []byte(edited), 0o644))
	require.NoError(t, c.SyncDocument(path))

	change := decodeParams(t, fs.waitNotify(t, "textDocument/didChange"))
	doc := change["textDocument"].(map[string]any)
	assert.Equal(t, 2.0, doc["version"], "versions increase monotonically per document")

	changes := change["contentChanges"].([]any)
	require.Len(t, changes, 1)
	ev := changes[0].(map[string]any)
	assert.Contains(t, ev, "range", "incremental servers get a ranged change")

	// The meaningful invariant is not the exact minimal range but the
	// outcome: applying the change to the old text yields the new text.
	const before = "package main\n\nfunc Foo() {}\n\nfunc main() {\n\tFoo()\n}\n"
	var rng wireRange
	rawRange, err := json.Marshal(ev["range"])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(rawRange, &rng))
	start := offsetOf(before, fromWire(lineAt(splitLines(before), rng.Start.Line+1), rng.Start, c.encoding))
	end := offsetOf(before, fromWire(lineAt(splitLines(before), rng.End.Line+1), rng.End, c.encoding))
	got := before[:start] + ev["text"].(string) + before[end:]
	assert.Equal(t, edited, got, "applying the ranged change reconstructs the new text")
	assert.Less(t, len(ev["text"].(string)), len(edited), "only the replaced range is sent, not the whole document")

	assert.NotNil(t, fs.waitNotify(t, "textDocument/didSave"), "phi syncs after real saves, so didSave is truthful")
}

func TestSyncDocumentFallsBackToFullText(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, func(fs *fakeServer) {
		fs.handlers["initialize"] = func(*fakeServer, json.RawMessage, func(string, any)) any {
			return map[string]any{"capabilities": map[string]any{
				"positionEncoding": "utf-16",
				"textDocumentSync": 1, // full sync only
			}}
		}
	})
	path := writeTestDoc(t)
	require.NoError(t, c.SyncDocument(path))
	fs.waitNotify(t, "textDocument/didOpen")

	require.NoError(t, os.WriteFile(path, []byte("package main\n"), 0o644))
	require.NoError(t, c.SyncDocument(path))

	change := decodeParams(t, fs.waitNotify(t, "textDocument/didChange"))
	changes := change["contentChanges"].([]any)
	require.Len(t, changes, 1)
	ev := changes[0].(map[string]any)
	assert.NotContains(t, ev, "range", "full-sync servers get whole documents")
	assert.Equal(t, "package main\n", ev["text"])
}

// Versions must increase in send order even when concurrent syncs interleave.
func TestSyncDocumentVersionsMonotonic(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	require.NoError(t, c.SyncDocument(path))
	fs.waitNotify(t, "textDocument/didOpen")

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			text := "package main\n" + string(rune('a'+i)) + "\n"
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Error(err)
				return
			}
			if err := c.SyncDocument(path); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	quiesce(t, c)

	var versions []float64
	for {
		select {
		case note := <-fs.notesCh:
			if note.Method == "textDocument/didChange" {
				change := decodeParams(t, note.Params)
				versions = append(versions, change["textDocument"].(map[string]any)["version"].(float64))
			}
			continue
		case <-time.After(100 * time.Millisecond):
		}
		break
	}
	require.NotEmpty(t, versions, "concurrent syncs produced changes")
	for i := 1; i < len(versions); i++ {
		assert.Greater(t, versions[i], versions[i-1],
			"LSP requires monotonic document versions; got %v", versions)
	}
}

// A sync whose file read is older than one already applied is discarded
// instead of overwriting newer text with stale content.
func TestSyncDocumentStaleReadDiscarded(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)

	// Hand-seed an open document, then apply the newer read first. Each call
	// produces its own notifications, which the check below drains fully.
	require.NoError(t, c.docs.syncLocked(path, "old text", 1))
	require.NoError(t, c.docs.syncLocked(path, "newer text", 2))
	fs.waitNotify(t, "textDocument/didOpen")
	fs.waitNotify(t, "textDocument/didChange")
	fs.waitNotify(t, "textDocument/didSave")

	require.NoError(t, c.docs.syncLocked(path, "stale text", 1),
		"a stale sync is a no-op, not an error")

	uri := pathToURI(path)
	c.docs.mu.Lock()
	text := c.docs.openedText[uri]
	c.docs.mu.Unlock()
	assert.Equal(t, "newer text", text, "stale content must not overwrite newer")

	quiesce(t, c)
	noNotification(t, fs)
}

func TestSyncDocumentMissingFile(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	require.NoError(t, c.SyncDocument(path))
	fs.waitNotify(t, "textDocument/didOpen")

	missing := filepath.Join(t.TempDir(), "gone.go")
	err := c.SyncDocument(missing)
	require.Error(t, err, "syncing a missing document surfaces the read error")

	// A document that was open and then vanished is closed server-side.
	require.NoError(t, os.Remove(path))
	require.Error(t, c.SyncDocument(path))
	assert.NotNil(t, fs.waitNotify(t, "textDocument/didClose"),
		"a vanished document is closed so the server frees its state")
}

func TestOpenForQuerySyncsOnChange(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	require.NoError(t, c.SyncDocument(path))
	fs.waitNotify(t, "textDocument/didOpen")

	require.NoError(t, os.WriteFile(path, []byte("package main\n\nfunc Bar() {}\n"), 0o644))
	text, lines, err := c.docs.openForQuery(path)
	require.NoError(t, err)
	assert.Contains(t, text, "func Bar()")
	assert.Len(t, lines, 4, "the trailing newline yields a final empty protocol line")
	fs.waitNotify(t, "textDocument/didChange")
	fs.waitNotify(t, "textDocument/didSave")

	// The synced text is what the server has; a repeat query sends nothing.
	_, _, err = c.docs.openForQuery(path)
	require.NoError(t, err)
	quiesce(t, c)
	noNotification(t, fs)
}

func TestClientDiagnostics(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	path := writeTestDoc(t)
	assert.Empty(t, c.Diagnostics(path), "no publication means no diagnostics")

	publish := func(uri string) {
		raw, err := json.Marshal(map[string]any{
			"uri": uri,
			"diagnostics": []map[string]any{{
				"range": map[string]any{
					"start": map[string]any{"line": 1, "character": 0},
					"end":   map[string]any{"line": 1, "character": 4},
				},
				"severity": 2,
				"source":   "compiler",
				"code":     42,
				"message":  "unused",
			}},
		})
		require.NoError(t, err)
		c.dispatchNotification("textDocument/publishDiagnostics", raw)
	}

	publish(pathToURI(path))
	diags := c.Diagnostics(path)
	require.Len(t, diags, 1)
	assert.Equal(t, 2, diags[0].Range.Start.Line, "diagnostic lines are 1-based")
	assert.Equal(t, SeverityWarning, diags[0].Severity)
	assert.Equal(t, "42", diags[0].Code, "numeric codes stringify")

	// The same URI in an equivalently-spelled form replaces the stored set.
	publish(canonicalURI(pathToURI(path)))
	assert.Len(t, c.Diagnostics(path), 1)

	// An empty publication clears the entry.
	raw, err := json.Marshal(map[string]any{"uri": pathToURI(path), "diagnostics": []any{}})
	require.NoError(t, err)
	c.dispatchNotification("textDocument/publishDiagnostics", raw)
	assert.Empty(t, c.Diagnostics(path))

	// Diagnostics for other files do not leak in.
	publish(pathToURI(filepath.Join(t.TempDir(), "other.go")))
	assert.Empty(t, c.Diagnostics(path))
}
