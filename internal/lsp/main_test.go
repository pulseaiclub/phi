package lsp

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// phiFakeServerEnv turns this test binary into a canned language server, so
// Manager tests exercise the real spawn path without installed servers.
// phiFakeServerCrash makes it answer initialize and then exit, to exercise
// the Manager's crash-restart bound. phiFakeServerDie makes it exit before
// answering anything: the spawn succeeds but no handshake ever completes.
// phiFakeServerMarker appends a line to the named file on every spawn, so
// tests can count processes.
const (
	phiFakeServerEnv    = "PHI_TEST_LSP_FAKE"
	phiFakeServerCrash  = "PHI_TEST_LSP_FAKE_CRASH"
	phiFakeServerDie    = "PHI_TEST_LSP_FAKE_DIE"
	phiFakeServerMarker = "PHI_TEST_LSP_FAKE_MARKER"
)

func TestMain(m *testing.M) {
	if os.Getenv(phiFakeServerEnv) != "" {
		if marker := os.Getenv(phiFakeServerMarker); marker != "" {
			// Append, not truncate: spawn-count assertions read the file.
			if f, err := os.OpenFile(marker, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
				_, _ = f.WriteString("spawned\n")
				_ = f.Close()
			}
		}
		if os.Getenv(phiFakeServerDie) != "" {
			os.Exit(1) // spawn succeeds; the handshake never completes
		}
		fs := newFakeServer()
		if os.Getenv(phiFakeServerCrash) != "" {
			// Answer the handshake, then die: the Manager must bound the
			// respawn cycle this causes.
			fs.handlers["initialize"] = func(s *fakeServer, _ json.RawMessage, _ func(string, any)) any {
				s.requestExit()
				return defaultInitializeResult()
			}
		}
		fs.serve(bufio.NewReader(os.Stdin), os.Stdout)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeServer answers the requests phi's client sends with canned results, and
// records every notification for assertions. One implementation serves both
// the in-process pipe harness and the re-executed subprocess.
type fakeServer struct {
	mu        sync.Mutex
	handlers  map[string]handlerFunc
	notes     []recorded    // notifications, in arrival order
	responses []recorded    // responses to direct client.reply calls
	notesCh   chan recorded // delivered under mu; never closed
	exit      bool          // answer one more message, then stop the process
}

type handlerFunc func(s *fakeServer, params json.RawMessage, push func(method string, params any)) any

type recorded struct {
	Method string
	Params json.RawMessage
}

// noReply is a handler result that leaves the request unanswered: the client
// waits until cancellation, exactly as against a real server.
var noReply struct{}

func newFakeServer() *fakeServer {
	fs := &fakeServer{
		handlers: map[string]handlerFunc{},
		notesCh:  make(chan recorded, 64),
	}
	fs.handlers["initialize"] = func(_ *fakeServer, _ json.RawMessage, _ func(string, any)) any {
		return defaultInitializeResult()
	}
	// Definition echoes the requested document: the target always exists, so
	// column conversion reads real lines.
	fs.handlers["textDocument/definition"] = func(_ *fakeServer, params json.RawMessage, _ func(string, any)) any {
		uri := textDocumentURI(params)
		return map[string]any{"uri": uri, "range": cannedRange()}
	}
	fs.handlers["textDocument/references"] = func(_ *fakeServer, params json.RawMessage, _ func(string, any)) any {
		uri := textDocumentURI(params)
		return []map[string]any{
			{"uri": uri, "range": cannedRange()},
			{"uri": uri, "range": map[string]any{
				"start": map[string]any{"line": 5, "character": 2},
				"end":   map[string]any{"line": 5, "character": 5},
			}},
		}
	}
	fs.handlers["textDocument/hover"] = func(_ *fakeServer, _ json.RawMessage, _ func(string, any)) any {
		return map[string]any{
			"contents": map[string]any{"kind": "markdown", "value": "**Foo** prints things."},
		}
	}
	fs.handlers["textDocument/documentSymbol"] = func(_ *fakeServer, _ json.RawMessage, _ func(string, any)) any {
		return []map[string]any{{
			"name": "Foo", "kind": 12,
			"range":          cannedRange(),
			"selectionRange": cannedRange(),
			"children": []map[string]any{{
				"name": "bar", "kind": 8,
				"range":          cannedRange(),
				"selectionRange": cannedRange(),
			}},
		}}
	}
	// Opening a document publishes one diagnostic for it, so tests can see
	// the diagnostics pipeline end to end.
	fs.handlers["textDocument/didOpen"] = func(_ *fakeServer, params json.RawMessage, push func(string, any)) any {
		uri := textDocumentURI(params)
		if uri == "" {
			return nil
		}
		push("textDocument/publishDiagnostics", map[string]any{
			"uri": uri,
			"diagnostics": []map[string]any{{
				"range": map[string]any{
					"start": map[string]any{"line": 1, "character": 0},
					"end":   map[string]any{"line": 1, "character": 8},
				},
				"severity": 1,
				"source":   "fake",
				"code":     "E001",
				"message":  "fake oops",
			}},
		})
		return nil
	}
	return fs
}

// requestExit makes the serve loop stop the process after the current
// message is handled: a server that dies mid-session, for restart tests.
func (fs *fakeServer) requestExit() {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.exit = true
}

func (fs *fakeServer) takeExit() bool {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	exit := fs.exit
	fs.exit = false
	return exit
}

// defaultInitializeResult is the canned initialize answer: utf-8 positions
// and incremental sync.
func defaultInitializeResult() any {
	return map[string]any{
		"capabilities": map[string]any{
			"positionEncoding": "utf-8",
			"textDocumentSync": 2,
			"hoverProvider":    true,
		},
	}
}

// cannedRange points into line 3 of writeTestDoc's file ("func Foo() {}"),
// on the symbol itself.
func cannedRange() map[string]any {
	return map[string]any{
		"start": map[string]any{"line": 2, "character": 5},
		"end":   map[string]any{"line": 2, "character": 8},
	}
}

// textDocumentURI pulls the document uri out of request params.
func textDocumentURI(params json.RawMessage) string {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	_ = json.Unmarshal(params, &p)
	return p.TextDocument.URI
}

// on registers or replaces the handler for a method.
func (fs *fakeServer) on(method string, fn handlerFunc) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.handlers[method] = fn
}

// serve reads framed messages until EOF, answering requests and recording
// notifications.
func (fs *fakeServer) serve(in *bufio.Reader, out io.Writer) {
	for {
		msg, err := readFrame(in)
		if err != nil {
			return
		}
		if msg.isResponse() {
			// Only client.reply calls exercised directly by tests land here;
			// the serve loop records the full response instead of answering
			// itself.
			body, _ := json.Marshal(msg)
			fs.mu.Lock()
			fs.responses = append(fs.responses, recorded{Method: msg.Method, Params: body})
			fs.mu.Unlock()
			continue
		}
		push := func(m string, p any) {
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": m, "params": p})
			_, _ = out.Write(frame(body))
		}
		if len(msg.ID) > 0 {
			fs.answer(out, msg.ID, msg.Method, msg.Params)
			if fs.takeExit() {
				// The crash-mode server dies only after swallowing the
				// client's next frame (the initialized notification), so
				// the handshake always completes before the exit.
				_, _ = readFrame(in)
				return
			}
			continue
		}
		fs.record(msg.Method, msg.Params)
		// Notifications may carry handlers too: didOpen pushes diagnostics.
		fs.mu.Lock()
		fn := fs.handlers[msg.Method]
		fs.mu.Unlock()
		if fn != nil {
			fn(fs, msg.Params, push)
		}
	}
}

// answer dispatches one request and writes its response. Unknown methods get
// a null result: the fake speaks every dialect the tests need and nothing
// else.
func (fs *fakeServer) answer(out io.Writer, id json.RawMessage, method string, params json.RawMessage) {
	fs.mu.Lock()
	fn := fs.handlers[method]
	fs.mu.Unlock()

	var result any
	if fn != nil {
		result = fn(fs, params, func(m string, p any) {
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": m, "params": p})
			_, _ = out.Write(frame(body))
		})
	}
	if result == noReply {
		return // the request stays open until the client gives up
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	if err != nil {
		return
	}
	_, _ = out.Write(frame(body))
}

// waitResponses blocks until n responses to direct reply calls arrived and
// returns them in order.
func (fs *fakeServer) waitResponses(t *testing.T, n int) []recorded {
	t.Helper()
	require.Eventually(t, func() bool {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return len(fs.responses) >= n
	}, 2*time.Second, 5*time.Millisecond, "expected %d responses, got %v", n, fs.notifiedMethods())
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.responses[:n:n]
}

func (fs *fakeServer) record(method string, params json.RawMessage) {
	fs.mu.Lock()
	fs.notes = append(fs.notes, recorded{Method: method, Params: params})
	fs.mu.Unlock()
	select {
	case fs.notesCh <- recorded{Method: method, Params: params}:
	default:
	}
}

// waitNotify blocks until the given notification arrives, with its params.
func (fs *fakeServer) waitNotify(t *testing.T, method string) json.RawMessage {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case note := <-fs.notesCh:
			if note.Method == method {
				return note.Params
			}
		case <-deadline:
			t.Fatalf("no %s notification within 2s; got %v", method, fs.notifiedMethods())
		}
	}
}

// notifiedMethods lists recorded notification methods for failure messages.
func (fs *fakeServer) notifiedMethods() []string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	out := make([]string, 0, len(fs.notes))
	for _, n := range fs.notes {
		out = append(out, n.Method)
	}
	return out
}

// newPipeClient wires a client to an in-process fake server, bypassing
// exec: the same read/write loops and handshake as a real spawn.
func newPipeClient(t *testing.T, tune func(*fakeServer)) (*Client, *fakeServer) {
	t.Helper()

	fs := newFakeServer()
	if tune != nil {
		tune(fs)
	}

	// os.Pipe returns (read end, write end). Wire client -> server, then
	// server -> client, so each side owns one write end.
	serverIn, clientOut, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	clientIn, serverOut, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}

	c := newClient(ServerDef{Name: "fake", Exts: []string{".go"}, DefaultLang: "go"}, t.TempDir(),
		clientOut, bufio.NewReaderSize(clientIn, 64<<10), nil)
	go fs.serve(bufio.NewReader(serverIn), serverOut)

	if err := c.initialize(t.Context()); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	t.Cleanup(func() {
		c.Shutdown()
		_ = clientOut.Close()
		_ = clientIn.Close()
		_ = serverIn.Close()
		_ = serverOut.Close()
	})
	return c, fs
}

// writeTestDoc writes a source file the queries can run against, with the
// symbol Foo on line 3.
func writeTestDoc(t *testing.T) string {
	t.Helper()
	// filepath.Join keeps separators native, so paths echoed back by the
	// fake server compare equal on every platform.
	path := filepath.Join(t.TempDir(), "main.go")
	const src = "package main\n\nfunc Foo() {}\n\nfunc main() {\n\tFoo()\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatalf("write doc: %v", err)
	}
	return path
}
