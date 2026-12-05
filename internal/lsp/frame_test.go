package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrame(t *testing.T) {
	t.Parallel()
	got := frame([]byte(`{"a":1}`))
	assert.Equal(t,
		"Content-Length: 7\r\n\r\n{\"a\":1}",
		string(got),
		"frames carry the byte length, CRLF header terminator, and blank line")
}

func TestReadFrame(t *testing.T) {
	t.Parallel()
	body := `{"jsonrpc":"2.0","method":"exit","params":1}`
	r := bufio.NewReader(strings.NewReader(
		"Content-Type: application/vscode-jsonrpc; charset=utf-8\r\n" +
			fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body)) +
			body))
	msg, err := readFrame(r)
	require.NoError(t, err)
	assert.Equal(t, "exit", msg.Method)
	assert.Nil(t, msg.Error)
}

// A response is a message with an id and no method; a server request has both.
func TestRpcMessageKinds(t *testing.T) {
	t.Parallel()
	var resp rpcMessage
	require.NoError(t, json.Unmarshal([]byte(`{"jsonrpc":"2.0","id":7,"result":null}`), &resp))
	assert.True(t, resp.isResponse())
	id, ok := resp.responseID()
	assert.True(t, ok, "numeric ids decode")
	assert.EqualValues(t, 7, id)

	var strID rpcMessage
	require.NoError(t, json.Unmarshal([]byte(`{"jsonrpc":"2.0","id":"7","result":null}`), &strID))
	got, ok := strID.responseID()
	assert.True(t, ok, "a gateway echoing ids as strings still identifies the call")
	assert.EqualValues(t, 7, got)

	var req rpcMessage
	require.NoError(t, json.Unmarshal([]byte(`{"jsonrpc":"2.0","id":3,"method":"ping"}`), &req))
	assert.False(t, req.isResponse(), "a message with a method is a request, not a response")

	var note rpcMessage
	require.NoError(t, json.Unmarshal([]byte(`{"jsonrpc":"2.0","method":"exit"}`), &note))
	assert.False(t, note.isResponse())
	_, ok = note.responseID()
	assert.False(t, ok, "notifications carry no id")
}

func TestReadFrameRejectsBadLength(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		header string
	}{
		{"zero length", "Content-Length: 0\r\n\r\n"},
		{"missing length", "Content-Type: text/plain\r\n\r\n"},
		{"non-numeric length", "Content-Length: abc\r\n\r\n"},
		{"oversized length", "Content-Length: 99999999\r\n\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := readFrame(bufio.NewReader(strings.NewReader(tt.header)))
			require.Error(t, err)
			assert.True(t, assert.ErrorIs(t, err, errFrame, "framing failures must be recognizable"))
		})
	}
}

// A header line that never terminates would otherwise buffer forever.
func TestReadFrameRejectsRunawayHeader(t *testing.T) {
	t.Parallel()
	runaway := strings.Repeat("x", 32<<10) // past maxHeaderLineLen, no newline
	_, err := readFrame(bufio.NewReader(strings.NewReader(runaway)))
	require.Error(t, err)
	assert.True(t, assert.ErrorIs(t, err, errFrame, "runaway headers must be recognizable"))
}

// Undersized reader buffers exercise the chunked header-accumulation path.
func TestReadFrameLongHeaderAcrossChunks(t *testing.T) {
	t.Parallel()
	body := `{"jsonrpc":"2.0","method":"exit"}`
	header := "Content-Length: " // no length yet — completed on the next line
	r := bufio.NewReaderSize(strings.NewReader(header+"\r\n42\r\n\r\n"+body), 8)
	_, err := readFrame(r)
	require.Error(t, err, "a malformed length still fails, but through the chunked path")

	r = bufio.NewReaderSize(strings.NewReader(
		"Content-Length: 33\r\n\r\n"+body+"\nContent-Length: 33\r\n\r\n"+body), 8)
	msg, err := readFrame(r)
	require.NoError(t, err)
	assert.Equal(t, "exit", msg.Method)
}

func TestReadFrameEOF(t *testing.T) {
	t.Parallel()
	_, err := readFrame(bufio.NewReader(&bytes.Buffer{}))
	assert.ErrorIs(t, err, io.EOF, "a closed stream surfaces as EOF")
}

func TestHeaderHelpers(t *testing.T) {
	t.Parallel()
	name, val, ok := cutHeaderField([]byte("  Content-Length :  42 "))
	require.True(t, ok)
	assert.Equal(t, "Content-Length", string(name))
	assert.Equal(t, "42", string(val))

	_, _, ok = cutHeaderField([]byte("no colon here"))
	assert.False(t, ok, "a header line without a colon is not a field")

	assert.True(t, isContentLength([]byte("CONTENT-LENGTH")))
	assert.True(t, isContentLength([]byte("content-length")))
	assert.False(t, isContentLength([]byte("content-type")))
	assert.False(t, isContentLength([]byte("content-lengths")))

	n, ok := parseHeaderInt([]byte("007"))
	assert.True(t, ok)
	assert.Equal(t, 7, n)

	_, ok = parseHeaderInt([]byte(""))
	assert.False(t, ok)
	_, ok = parseHeaderInt([]byte("12x"))
	assert.False(t, ok)
	_, ok = parseHeaderInt([]byte("999999999999999999999"))
	assert.False(t, ok, "values beyond the frame cap are rejected, not overflowed")
}
