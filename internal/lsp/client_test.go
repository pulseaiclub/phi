package lsp

// Tests for the Client object: handshake negotiation, replies to
// server-initiated requests, progress tracking, and constructor failures.

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The handshake negotiates the position encoding the server picked.
func TestInitializeNegotiation(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil) // default fake answers utf-8 + incremental
	assert.Equal(t, "fake", c.Name())
	assert.Equal(t, "utf-8", c.encoding, "the server's encoding answer wins")
	assert.True(t, c.incremental, "textDocumentSync 2 means ranged changes")
	assert.True(t, c.incrementalSync(), "the accessor mirrors the field")
	assert.Equal(t, "utf-8", c.positionEncoding())
}

func TestInitializeDefaults(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, func(fs *fakeServer) {
		fs.handlers["initialize"] = func(*fakeServer, json.RawMessage, func(string, any)) any {
			return map[string]any{"capabilities": map[string]any{}}
		}
	})
	assert.Equal(t, "utf-16", c.encoding, "the spec default applies when the server is silent")
	assert.False(t, c.incremental, "an absent sync capability means full-text changes")
}

// The client answers server-initiated housekeeping requests, so servers that
// wait for replies do not stall.
func TestClientAnswersServerRequests(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)

	c.reply([]byte(`11`), "workspace/configuration", []byte(`{"items":[{},{},{}]}`))
	c.reply([]byte(`12`), "workspace/workspaceFolders", nil)
	c.reply([]byte(`13`), "textDocument/codeAction", nil)

	responses := fs.waitResponses(t, 3)
	config, folders, codeAction := responses[0], responses[1], responses[2]

	var items struct {
		Result []json.RawMessage `json:"result"`
		Error  *rpcError         `json:"error"`
	}
	require.NoError(t, json.Unmarshal(config.Params, &items))
	require.Len(t, items.Result, 3, "one configuration object per requested item")

	require.NoError(t, json.Unmarshal(folders.Params, &items))
	require.Len(t, items.Result, 1, "the workspace folder is named")

	var errResp struct {
		Error *rpcError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(codeAction.Params, &errResp))
	require.NotNil(t, errResp.Error, "unsupported requests answer method-not-found, per spec")
	assert.Equal(t, -32601, errResp.Error.Code)
}

// Busy tracks $/progress begin/end pairs and floors at zero.
func TestBusyTracking(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	assert.False(t, c.Busy())

	progress := func(kind string) {
		raw, _ := json.Marshal(map[string]any{"value": map[string]any{"kind": kind}})
		c.dispatchNotification("$/progress", raw)
	}
	progress("begin")
	progress("begin")
	assert.True(t, c.Busy(), "two begins mean indexing")

	progress("end")
	progress("end")
	progress("end")
	assert.False(t, c.Busy(), "a stray end must not drive the counter negative")

	assert.NotPanics(t, func() {
		c.dispatchNotification("textDocument/publishDiagnostics", []byte(`"junk"`))
	}, "malformed notifications are dropped, not fatal")
}

// Spawning a missing binary or a server that dies mid-handshake fails the
// constructor instead of returning a half-initialized client.
func TestNewClientFailure(t *testing.T) {
	t.Parallel()
	_, err := NewClient(t.Context(),
		ServerDef{Name: "gone", Cmd: []string{"phi-lsp-not-a-real-server"}}, t.TempDir())
	require.Error(t, err, "a missing binary is a constructor error")

	_, err = NewClient(t.Context(), ServerDef{Name: "falsey", Cmd: []string{"false"}}, t.TempDir())
	require.Error(t, err, "a server that exits during the handshake is a constructor error")
}
