package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/pulseaiclub/phi/internal/version"
)

// initTimeout bounds the initialize handshake; a hung server must not wedge
// the first query forever. The Manager applies it to every spawn.
const initTimeout = 30 * time.Second

// Client drives one language server subprocess over stdio JSON-RPC. It
// composes the transport (conn), document synchronization (documents), and
// the diagnostics store, and answers code-intelligence queries against its
// open documents.
//
// Once the server dies, queries fail fast with the cause; the Manager
// decides whether to respawn.
type Client struct {
	def  ServerDef
	root string

	conn *conn
	docs *documents
	diag *diagnostics

	// encoding and incremental are negotiated once during initialize, before
	// start publishes the client to the Manager, so they are read without a
	// lock afterwards.
	// encoding is how the server counts character offsets: "utf-8", "utf-16"
	// (the spec default) or "utf-32".
	encoding string
	// incremental is true when the server advertised incremental
	// textDocumentSync. Only then may didChange carry ranged edits; otherwise
	// the full text is always sent.
	incremental bool

	// indexing tracks $/progress tokens so callers can tell "no answer" from
	// "the server is still indexing the workspace".
	indexing atomic.Int32
}

// newClient composes a client over an already-open transport: the conn
// goroutines run by the time it returns. Used by NewClient and by tests,
// which hand-wire the transport instead of spawning a process.
func newClient(def ServerDef, root string, in io.WriteCloser, out *bufio.Reader, cmd *exec.Cmd) *Client {
	c := &Client{
		def:      def,
		root:     root,
		encoding: "utf-16",
	}
	c.conn = newConn(def.Name, in, out, cmd, c.dispatchNotification, c.reply)
	c.docs = newDocuments(c, c.def.LanguageID)
	c.diag = newDiagnostics()
	return c
}

// NewClient spawns the language server described by def in root and completes
// the initialize handshake. The returned client is ready for queries; a
// failed spawn or handshake returns an error and no half-initialized client.
func NewClient(ctx context.Context, def ServerDef, root string) (*Client, error) {
	in, out, cmd, err := spawnStdio(def.Name, def.Cmd, root)
	if err != nil {
		return nil, err
	}
	c := newClient(def, root, in, out, cmd)
	if err := c.initialize(ctx); err != nil {
		c.Shutdown()
		return nil, err
	}
	return c, nil
}

// Name is the stable server identifier from the definition (e.g. "gopls").
func (c *Client) Name() string { return c.def.Name }

// Busy reports whether the server is still indexing the workspace.
func (c *Client) Busy() bool { return c.indexing.Load() > 0 }

// alive is the fail-fast liveness check: the server's death cause while
// dead, nil otherwise.
func (c *Client) alive() error { return c.conn.alive() }

// notify marshals and sends a notification, waiting for the flush.
func (c *Client) notify(method string, params any) error {
	return c.conn.notify(method, params)
}

// positionEncoding is how the server counts character offsets (utf-8, utf-16
// or utf-32), negotiated during initialize.
func (c *Client) positionEncoding() string { return c.encoding }

// incrementalSync reports whether didChange may carry ranged edits.
func (c *Client) incrementalSync() bool { return c.incremental }

// initialize runs the LSP handshake: initialize request, then the initialized
// notification. It negotiates the position encoding and text-document sync
// mode before any other traffic. Construction-time: NewClient and the test
// harness call it exactly once, before the client is used for anything else.
func (c *Client) initialize(ctx context.Context) error {
	params := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   pathToURI(c.root),
		"clientInfo": map[string]string{
			"name":    "phi",
			"version": version.Version,
		},
		"workspaceFolders": []any{
			map[string]string{"uri": pathToURI(c.root), "name": filepath.Base(c.root)},
		},
		"capabilities": map[string]any{
			"general": map[string]any{
				// Ask for byte offsets so we can skip UTF-16 conversion where
				// the server is willing; we handle either answer.
				"positionEncodings": []string{"utf-8", "utf-16"},
			},
			"workspace": map[string]any{
				"workspaceFolders": true,
				"configuration":    true,
				"symbol":           map[string]any{"dynamicRegistration": false},
			},
			"textDocument": map[string]any{
				"synchronization": map[string]any{"didSave": true, "dynamicRegistration": false},
				"definition":      map[string]any{"linkSupport": true},
				"references":      map[string]any{"dynamicRegistration": false},
				"documentSymbol": map[string]any{
					"hierarchicalDocumentSymbolSupport": true,
					"dynamicRegistration":               false,
				},
				// Order matters: servers pick the first format they support.
				"hover":              map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"publishDiagnostics": map[string]any{"relatedInformation": false},
			},
			"window": map[string]any{"workDoneProgress": true},
		},
		"initializationOptions": c.def.InitOptions,
	}

	var res struct {
		Capabilities struct {
			PositionEncoding string          `json:"positionEncoding"`
			TextDocumentSync json.RawMessage `json:"textDocumentSync"`
		} `json:"capabilities"`
	}
	if err := c.conn.call(ctx, "initialize", params, &res); err != nil {
		return fmt.Errorf("initialize %s: %w", c.def.Name, err)
	}
	// Written before start publishes the client to the Manager, so no
	// concurrent reader can race these plain writes.
	if res.Capabilities.PositionEncoding != "" {
		c.encoding = res.Capabilities.PositionEncoding
	}
	c.incremental = parseIncrementalSync(res.Capabilities.TextDocumentSync)

	return c.notify("initialized", map[string]any{})
}

// reply answers a server-initiated request. phi advertises only the
// capabilities it implements, so the benign housekeeping requests get an
// empty result and everything else a method-not-found error, as the spec
// requires — a server that never hears back can stall.
func (c *Client) reply(id json.RawMessage, method string, params json.RawMessage) {
	var result any
	switch method {
	case "workspace/configuration":
		// One empty configuration object per requested item: servers merge
		// their defaults with whatever they find on their own.
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		n := 1
		if json.Unmarshal(params, &p) == nil && len(p.Items) > 0 {
			n = len(p.Items)
		}
		items := make([]any, n)
		for i := range items {
			items[i] = map[string]any{}
		}
		result = items
	case "workspace/workspaceFolders":
		result = []any{map[string]string{"uri": pathToURI(c.root), "name": filepath.Base(c.root)}}
	case "ping", "window/workDoneProgress/create", "client/registerCapability", "client/unregisterCapability":
		result = map[string]any{}
	default:
		c.conn.sendReply(id, &rpcError{Code: -32601, Message: "method not found: " + method}, nil)
		return
	}
	c.conn.sendReply(id, nil, result)
}

// dispatchNotification routes server notifications we care about; everything
// else is dropped.
func (c *Client) dispatchNotification(method string, params json.RawMessage) {
	switch method {
	case "$/progress":
		var p struct {
			Value struct {
				Kind string `json:"kind"`
			} `json:"value"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		switch p.Value.Kind {
		case "begin":
			c.indexing.Add(1)
		case "end":
			// Floor at zero: a stray "end" without a matching "begin" must
			// not drive the counter negative.
			for {
				v := c.indexing.Load()
				if v <= 0 || c.indexing.CompareAndSwap(v, v-1) {
					break
				}
			}
		}
	case "textDocument/publishDiagnostics":
		c.diag.store(params)
	}
}

// SyncDocument pushes the current on-disk contents of path to the server.
// Call it after phi writes a file so later queries and diagnostics see the
// new text.
func (c *Client) SyncDocument(path string) error { return c.docs.sync(path) }

// CloseDocument tells the server the file is no longer of interest, letting
// it free ASTs and file memory. Documents the server never saw are a no-op.
func (c *Client) CloseDocument(path string) { c.docs.close(path) }

// Diagnostics returns the latest diagnostics the server published for path,
// in server order. An empty slice means either no diagnostics or no answer
// yet — the two are indistinguishable by design.
func (c *Client) Diagnostics(path string) []Diagnostic { return c.diag.get(path) }

// Shutdown closes the session cleanly. Idempotent — Manager.Close and a
// failed start can both trigger it, concurrently.
func (c *Client) Shutdown() { c.conn.close() }

// Definition resolves the symbol at pos to the site(s) that define it.
func (c *Client) Definition(ctx context.Context, path string, pos Position) ([]Location, error) {
	return c.locate(ctx, "textDocument/definition", path, pos, nil)
}

// References resolves the symbol at pos to all sites that reference it,
// including its declaration.
func (c *Client) References(ctx context.Context, path string, pos Position) ([]Location, error) {
	return c.locate(ctx, "textDocument/references", path, pos, map[string]any{
		"context": map[string]any{"includeDeclaration": true},
	})
}

// locate runs one position-based request and normalizes the shapes a server
// may answer with: a single Location or LocationLink, an array of either, or
// null for "no result".
func (c *Client) locate(
	ctx context.Context,
	method, path string,
	pos Position,
	extra map[string]any,
) ([]Location, error) {
	_, lines, err := c.docs.openForQuery(path)
	if err != nil {
		return nil, err
	}
	lineText := lineAt(lines, pos.Line)
	params := map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(path)},
		// toWire clamps columns off the end of the line, so a stale caller
		// position degrades to end-of-line instead of failing the query.
		"position": toWire(lineText, pos.Line, pos.Column-1, c.encoding),
	}
	maps.Copy(params, extra)

	var raw json.RawMessage
	if err := c.conn.call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	return c.resolveLocations(raw)
}

// resolveLocations decodes raw (null, one location-or-link, or an array) and
// converts the hits into phi Locations with byte-accurate positions.
func (c *Client) resolveLocations(raw json.RawMessage) ([]Location, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []Location{}, nil
	}

	var single wireLocationOrLink
	if err := json.Unmarshal(trimmed, &single); err == nil &&
		(single.URI != "" || single.TargetURI != "") {
		return c.convertLocations([]wireLocationOrLink{single})
	}

	var many []wireLocationOrLink
	if err := json.Unmarshal(trimmed, &many); err != nil {
		return nil, fmt.Errorf("decode locations: %w", err)
	}
	return c.convertLocations(many)
}

// convertLocations turns wire hits into phi Locations, reading each target
// file once to convert columns exactly. Hits whose target is not a file URI
// or no longer exists are dropped rather than failing the whole query.
func (c *Client) convertLocations(links []wireLocationOrLink) ([]Location, error) {
	lineCache := map[string][]string{}
	out := make([]Location, 0, len(links))
	for _, link := range links {
		wireLoc, ok := link.toLocation()
		if !ok {
			continue
		}
		path, err := uriToPath(wireLoc.URI)
		if err != nil {
			continue
		}
		lines, cached := lineCache[path]
		if !cached {
			text, err := readFile(path)
			if err != nil {
				continue
			}
			lines = splitLines(text)
			lineCache[path] = lines
		}
		out = append(out, Location{
			Path:  path,
			Range: wireRangeToRange(lines, wireLoc.Range, c.encoding),
		})
	}
	return out, nil
}

// Hover asks the server what the symbol at pos is.
func (c *Client) Hover(ctx context.Context, path string, pos Position) (*Hover, error) {
	_, lines, err := c.docs.openForQuery(path)
	if err != nil {
		return nil, err
	}
	lineText := lineAt(lines, pos.Line)
	var raw struct {
		Contents json.RawMessage `json:"contents"`
	}
	err = c.conn.call(ctx, "textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(path)},
		"position":     toWire(lineText, pos.Line, pos.Column-1, c.encoding),
	}, &raw)
	if err != nil {
		return nil, err
	}
	if len(raw.Contents) == 0 {
		return nil, nil
	}
	value := parseHover(raw.Contents)
	if value == "" {
		return nil, nil
	}
	return &Hover{Value: value}, nil
}

// DocumentSymbols returns the document outline, flattened with Depth
// mirroring the server's nesting.
func (c *Client) DocumentSymbols(ctx context.Context, path string) ([]Symbol, error) {
	if _, _, err := c.docs.openForQuery(path); err != nil {
		return nil, err
	}
	var raw []wireDocumentSymbol
	if err := c.conn.call(ctx, "textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(path)},
	}, &raw); err != nil {
		return nil, err
	}

	var out []Symbol
	var walk func(syms []wireDocumentSymbol, depth int)
	walk = func(syms []wireDocumentSymbol, depth int) {
		for _, s := range syms {
			rng := s.SelectionRange
			if s.Location != nil {
				rng = s.Location.Range // symbolInformation form
			}
			kind, ok := symbolKindNames[s.Kind]
			if !ok {
				kind = "symbol"
			}
			out = append(out, Symbol{
				Name:  s.Name,
				Kind:  kind,
				Line:  rng.Start.Line + 1,
				Depth: depth,
			})
			if len(s.Children) > 0 {
				walk(s.Children, depth+1)
			}
		}
	}
	walk(raw, 0)
	return out, nil
}
