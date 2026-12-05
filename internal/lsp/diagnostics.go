package lsp

import (
	"encoding/json"
	"sync"
)

// diagnostics stores the latest per-file diagnostic sets a server published.
type diagnostics struct {
	mu    sync.RWMutex
	byURI map[string][]Diagnostic
}

func newDiagnostics() *diagnostics {
	return &diagnostics{byURI: map[string][]Diagnostic{}}
}

// store decodes a textDocument/publishDiagnostics notification and replaces
// the stored set for its URI. An empty set clears the entry: servers publish
// the full list for a file, not a delta.
func (d *diagnostics) store(params json.RawMessage) {
	var p struct {
		URI         string        `json:"uri"`
		Diagnostics []wireDiagRaw `json:"diagnostics"`
	}
	if json.Unmarshal(params, &p) != nil || p.URI == "" {
		return
	}
	diags := make([]Diagnostic, 0, len(p.Diagnostics))
	for _, w := range p.Diagnostics {
		diags = append(diags, w.toDiagnostic())
	}
	uri := canonicalURI(p.URI)
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(diags) == 0 {
		delete(d.byURI, uri)
	} else {
		d.byURI[uri] = diags
	}
}

// get returns the latest set published for path, in server order. An empty
// slice means either no diagnostics or no answer yet — the two are
// indistinguishable by design.
func (d *diagnostics) get(path string) []Diagnostic {
	uri := canonicalURI(pathToURI(path))
	d.mu.RLock()
	defer d.mu.RUnlock()
	list := d.byURI[uri]
	out := make([]Diagnostic, len(list))
	copy(out, list)
	return out
}
