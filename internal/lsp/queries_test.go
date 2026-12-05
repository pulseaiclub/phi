package lsp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefinitionLocation(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	path := writeTestDoc(t)

	locs, err := c.Definition(t.Context(), path, Position{Line: 3, Column: 6})
	require.NoError(t, err)
	require.Len(t, locs, 1, "the fake answers a single location")
	assert.Equal(t, path, locs[0].Path)
	assert.Equal(t, 3, locs[0].Range.Start.Line, "wire line 2 shifts to 1-based line 3")
	assert.Equal(t, 6, locs[0].Range.Start.Column, "wire character 5 shifts to byte column 6")
	assert.Equal(t, 9, locs[0].Range.End.Column)
}

// Servers may answer definitions with LocationLink objects carrying target
// ranges; the selection range wins.
func TestDefinitionLocationLink(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	fs.on("textDocument/definition", func(_ *fakeServer, _ json.RawMessage, _ func(string, any)) any {
		return map[string]any{
			"targetUri":            pathToURI(path),
			"targetRange":          cannedRange(),
			"targetSelectionRange": cannedRange(),
		}
	})

	locs, err := c.Definition(t.Context(), path, Position{Line: 3, Column: 6})
	require.NoError(t, err)
	require.Len(t, locs, 1)
	assert.Equal(t, path, locs[0].Path, "links resolve to their target file")
}

func TestDefinitionNull(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	fs.on("textDocument/definition", func(*fakeServer, json.RawMessage, func(string, any)) any {
		return nil // server answer: null
	})

	locs, err := c.Definition(t.Context(), path, Position{Line: 3, Column: 6})
	require.NoError(t, err)
	assert.Empty(t, locs, "a null answer is no hits, not an error")
}

func TestReferences(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	path := writeTestDoc(t)

	locs, err := c.References(t.Context(), path, Position{Line: 6, Column: 3})
	require.NoError(t, err)
	require.Len(t, locs, 2)
	assert.Equal(t, path, locs[0].Path)
	assert.Equal(t, 3, locs[0].Range.Start.Line, "the canned range sits on the symbol line")
	assert.Equal(t, 6, locs[1].Range.Start.Line, "the second reference sits on wire line 5")
}

func TestReferencesIncludeDeclaration(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)

	var gotParams map[string]any
	fs.on("textDocument/references", func(_ *fakeServer, params json.RawMessage, _ func(string, any)) any {
		require.NoError(t, json.Unmarshal(params, &gotParams))
		return nil
	})
	_, err := c.References(t.Context(), path, Position{Line: 3, Column: 6})
	require.NoError(t, err)
	context := gotParams["context"].(map[string]any)
	assert.Equal(t, true, context["includeDeclaration"], "references include the declaration")
}

func TestHover(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)

	hover, err := c.Hover(t.Context(), path, Position{Line: 3, Column: 6})
	require.NoError(t, err)
	require.NotNil(t, hover)
	assert.Equal(t, "**Foo** prints things.", hover.Value)

	// A server with nothing to say answers null or empty contents.
	fs.on("textDocument/hover", func(*fakeServer, json.RawMessage, func(string, any)) any {
		return map[string]any{"contents": nil}
	})
	hover, err = c.Hover(t.Context(), path, Position{Line: 3, Column: 6})
	require.NoError(t, err)
	assert.Nil(t, hover, "empty contents mean no hover")
}

func TestDocumentSymbols(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	path := writeTestDoc(t)

	syms, err := c.DocumentSymbols(t.Context(), path)
	require.NoError(t, err)
	require.Len(t, syms, 2, "the tree flattens parent then child")
	assert.Equal(t, Symbol{Name: "Foo", Kind: "function", Line: 3, Depth: 0}, syms[0])
	assert.Equal(t, Symbol{Name: "bar", Kind: "field", Line: 3, Depth: 1}, syms[1])
}

// Flat servers answer with symbolInformation entries carrying a location.
func TestDocumentSymbolsFlatForm(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	fs.on("textDocument/documentSymbol", func(*fakeServer, json.RawMessage, func(string, any)) any {
		return []map[string]any{
			{"name": "Foo", "kind": 12, "location": map[string]any{"uri": pathToURI(path), "range": cannedRange()}},
			{"name": "Bar", "kind": 12, "location": map[string]any{"uri": pathToURI(path), "range": map[string]any{
				"start": map[string]any{"line": 0, "character": 0},
				"end":   map[string]any{"line": 0, "character": 3},
			}}},
		}
	})

	syms, err := c.DocumentSymbols(t.Context(), path)
	require.NoError(t, err)
	require.Len(t, syms, 2)
	assert.Equal(t, "Foo", syms[0].Name)
	assert.Equal(t, "Bar", syms[1].Name)
	for _, sym := range syms {
		assert.Equal(t, 0, sym.Depth, "flat symbolInformation entries have no nesting")
	}
}

func TestQueriesRejectMissingFiles(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	missing := t.TempDir() + "/nope.go"
	_, err := c.Definition(t.Context(), missing, Position{Line: 1, Column: 1})
	require.Error(t, err, "querying a file that does not exist is a caller error")

	_, err = c.Hover(t.Context(), missing, Position{Line: 1, Column: 1})
	require.Error(t, err)

	_, err = c.DocumentSymbols(t.Context(), missing)
	require.Error(t, err)
}

// Relative paths are refused before any server traffic: the manager resolves
// against the workspace root, so raw tool output must arrive absolute.
func TestQueriesRejectRelativePaths(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	err := c.SyncDocument("relative/main.go")
	require.Error(t, err, "document paths must be absolute")
}

// Positions past the end of a line clamp instead of failing the query.
func TestQueryPositionClamps(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	path := writeTestDoc(t)
	var gotPos map[string]any
	fs.on("textDocument/hover", func(_ *fakeServer, params json.RawMessage, _ func(string, any)) any {
		require.NoError(t, json.Unmarshal(params, &gotPos))
		return map[string]any{"contents": map[string]any{"kind": "plaintext", "value": "x"}}
	})

	_, err := c.Hover(t.Context(), path, Position{Line: 3, Column: 999})
	require.NoError(t, err)
	pos := gotPos["position"].(map[string]any)
	assert.LessOrEqual(t, pos["character"].(float64), 14.0, "columns past the line clamp to its length")
}
