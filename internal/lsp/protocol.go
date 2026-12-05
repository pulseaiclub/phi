package lsp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// This file holds the LSP wire types the client actually touches. Anything the
// protocol defines but phi never reads stays untyped json.RawMessage.

// wirePosition is a protocol position: 0-based line and a 0-based character
// offset counted in the negotiated encoding (UTF-8, UTF-16 or UTF-32 code
// units — the spec default is UTF-16).
type wirePosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// wireRange spans wirePosition start (inclusive) to end (exclusive).
type wireRange struct {
	Start wirePosition `json:"start"`
	End   wirePosition `json:"end"`
}

// wireLocation points at a file URI and a range inside it.
type wireLocation struct {
	URI   string    `json:"uri"`
	Range wireRange `json:"range"`
}

// wireLocationOrLink covers the two shapes a definition-style request may
// answer with: a Location, or a LocationLink carrying its target ranges.
type wireLocationOrLink struct {
	URI                  string     `json:"uri"`
	Range                wireRange  `json:"range"`
	TargetURI            string     `json:"targetUri"`
	TargetRange          *wireRange `json:"targetRange"`
	TargetSelectionRange *wireRange `json:"targetSelectionRange"`
}

// toLocation normalizes the two shapes. The selection range wins for links:
// it is the range of the symbol itself, which is what navigation wants to
// highlight, not the whole enclosing declaration the targetRange spans.
func (l wireLocationOrLink) toLocation() (wireLocation, bool) {
	if l.URI != "" {
		return wireLocation{URI: l.URI, Range: l.Range}, true
	}
	if l.TargetURI != "" {
		switch {
		case l.TargetSelectionRange != nil:
			return wireLocation{URI: l.TargetURI, Range: *l.TargetSelectionRange}, true
		case l.TargetRange != nil:
			return wireLocation{URI: l.TargetURI, Range: *l.TargetRange}, true
		default:
			return wireLocation{URI: l.TargetURI}, true
		}
	}
	return wireLocation{}, false
}

// wireDocumentSymbol covers both documentSymbol answer shapes: the
// hierarchical DocumentSymbol tree (children nested) and the flat
// SymbolInformation (location set, children always empty).
type wireDocumentSymbol struct {
	Name           string               `json:"name"`
	Kind           int                  `json:"kind"`
	Range          wireRange            `json:"range"`
	SelectionRange wireRange            `json:"selectionRange"`
	Children       []wireDocumentSymbol `json:"children"`
	Location       *wireLocation        `json:"location"`
}

// wireContentChange is one TextDocumentContentChangeEvent. Range is nil for a
// full-document change.
type wireContentChange struct {
	Range *wireRange `json:"range,omitempty"`
	Text  string     `json:"text"`
}

// rpcMessage is one JSON-RPC 2.0 message, either direction. ID, Method,
// Params, Result and Error are optional depending on the kind; json.RawMessage
// keeps unknown server payload shapes lossless until they are decoded.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is the error object of a failed JSON-RPC call.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("lsp error %d: %s", e.Code, e.Message) }

// isResponse reports whether msg answers a pending request: it carries an id
// and no method (a server-to-client request carries both).
func (m rpcMessage) isResponse() bool { return m.Method == "" && len(m.ID) > 0 }

// responseID decodes the numeric id of a response. Requests use integers, but
// a gateway that echoes them as numeric strings still identifies the call.
func (m rpcMessage) responseID() (int64, bool) {
	s := strings.Trim(string(m.ID), `"`)
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil
}

// symbolKindNames maps LSP SymbolKind numbers to display names. Kind numbers
// come from the spec; anything unlisted renders as "symbol".
var symbolKindNames = map[int]string{
	1:  "file",
	2:  "module",
	3:  "namespace",
	4:  "package",
	5:  "class",
	6:  "method",
	7:  "property",
	8:  "field",
	9:  "constructor",
	10: "enum",
	11: "interface",
	12: "function",
	13: "variable",
	14: "constant",
	15: "string",
	16: "number",
	17: "boolean",
	18: "array",
	19: "object",
	20: "key",
	21: "null",
	22: "enum member",
	23: "struct",
	24: "event",
	25: "operator",
	26: "type parameter",
}

// parseIncrementalSync reports whether an initialize result's
// textDocumentSync capability asks for incremental updates. The capability is
// either a number (0=none, 1=full, 2=incremental) or an object with a numeric
// "change" field. Anything unrecognized conservatively means full sync:
// sending a ranged change to a full-sync server would corrupt its copy of the
// document.
func parseIncrementalSync(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n == 2
	}
	var obj struct {
		Change *float64 `json:"change"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.Change != nil {
		return *obj.Change == 2
	}
	return false
}

// parseHover flattens the three hover contents shapes the spec allows — a
// MarkupContent object, a single MarkedString (string or object), or an array
// of MarkedStrings — into one body. Markdown survives untouched so callers
// render it; MarkedString objects keep their value only, since the language
// tag is decoration for a reader that already knows the file type.
func parseHover(raw json.RawMessage) string {
	var markup struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	// MarkupContent and typed MarkedString share the "value" field; both
	// surface their body directly.
	if err := json.Unmarshal(raw, &markup); err == nil && markup.Value != "" {
		return markup.Value
	}

	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return one
	}

	var many []json.RawMessage
	if err := json.Unmarshal(raw, &many); err != nil {
		return ""
	}
	parts := make([]string, 0, len(many))
	for _, item := range many {
		var s string
		if json.Unmarshal(item, &s) == nil {
			parts = append(parts, s)
			continue
		}
		var ms struct {
			Language string `json:"language"`
			Value    string `json:"value"`
		}
		if json.Unmarshal(item, &ms) == nil && ms.Value != "" {
			parts = append(parts, ms.Value)
		}
	}
	return strings.Join(nonEmpty(parts), "\n\n")
}

func nonEmpty(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
