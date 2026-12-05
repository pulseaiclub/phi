package lsp

// Tests for the conn transport object: request correlation, cancellation,
// and death handling, exercised through the pipe harness.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A call round-trips through the framing, pending map, and decode.
func TestCallRoundTrip(t *testing.T) {
	t.Parallel()
	c, _ := newPipeClient(t, nil)
	var res struct {
		Capabilities struct {
			PositionEncoding string `json:"positionEncoding"`
		} `json:"capabilities"`
	}
	require.NoError(t, c.conn.call(t.Context(), "workspace/symbol", map[string]any{"query": "x"}, &res),
		"unknown methods decode a null result into a zero value")

	require.NoError(t, c.conn.call(t.Context(), "textDocument/definition", nil, nil), "out may be nil")
}

func TestCallResultDecodeError(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	fs.on("textDocument/hover", func(*fakeServer, json.RawMessage, func(string, any)) any {
		return map[string]any{"contents": 42} // valid JSON, wrong shape
	})
	var out struct {
		Contents []int `json:"contents"`
	}
	err := c.conn.call(t.Context(), "textDocument/hover", nil, &out)
	require.Error(t, err, "a result the caller cannot decode is an error, not silence")
}

// A cancelled call frees its pending slot and tells the server to stop.
func TestCancelSendsCancelRequest(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	fs.on("textDocument/definition", func(*fakeServer, json.RawMessage, func(string, any)) any {
		return noReply // never answered: the client must give up on its own
	})

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	err := c.conn.call(ctx, "textDocument/definition", nil, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	params := fs.waitNotify(t, "$/cancelRequest")
	var p struct {
		ID int64 `json:"id"`
	}
	require.NoError(t, json.Unmarshal(params, &p))
	assert.NotZero(t, p.ID, "the cancel names the abandoned request id")

	c.conn.mu.RLock()
	assert.Empty(t, c.conn.pending, "cancelled calls must not leak pending slots")
	c.conn.mu.RUnlock()
}

// A dead connection fails fast instead of hanging: pending calls release and
// new writes return the cause.
func TestDeadConnFailsFast(t *testing.T) {
	t.Parallel()
	c, fs := newPipeClient(t, nil)
	fs.on("textDocument/definition", func(*fakeServer, json.RawMessage, func(string, any)) any {
		return noReply
	})

	// One call parked in the pending map.
	errCh := make(chan error, 1)
	go func() { errCh <- c.conn.call(t.Context(), "textDocument/definition", nil, nil) }()

	// Kill the write side: the next frame the writer flushes fails, which
	// marks the connection dead (before the sender observes the error).
	require.NoError(t, c.conn.in.Close())
	require.Error(t, c.conn.notify("ping", nil), "writes to a closed pipe fail")
	require.Error(t, c.conn.alive(), "the writer marks the connection dead on a failed flush")

	select {
	case err := <-errCh:
		require.Error(t, err, "the in-flight call unblocks with the death cause")
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight call hung after the connection died")
	}
	assert.False(t, c.Busy())
}

// stderrLog forwards complete lines and bounds a partial-line buffer.
func TestStderrLog(t *testing.T) {
	t.Parallel()
	w := &stderrLog{name: "gopls"}
	n, err := w.Write([]byte("partial"))
	assert.NoError(t, err)
	assert.Equal(t, len("partial"), n)

	n, err = w.Write([]byte(" line\nsecond line\n"))
	assert.NoError(t, err)
	assert.Equal(t, len(" line\nsecond line\n"), n)

	// A server that never terminates its output must not grow the buffer.
	big := make([]byte, 8<<10)
	_, err = w.Write(big)
	assert.NoError(t, err)
	assert.Empty(t, w.buf, "an oversized partial line is flushed")
}

// marshalMessage: requests carry ids, notifications do not.
func TestMarshalMessage(t *testing.T) {
	t.Parallel()
	req, err := marshalMessage("initialize", 4, map[string]any{"a": 1})
	require.NoError(t, err)
	assert.Contains(t, string(req), `"id":4`)
	assert.Contains(t, string(req), `"jsonrpc":"2.0"`)

	note, err := marshalMessage("exit", 0, nil)
	require.NoError(t, err)
	assert.NotContains(t, string(note), "id", "notifications carry no id")
	assert.NotContains(t, string(note), "params")
}
