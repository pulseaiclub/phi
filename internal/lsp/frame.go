package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// This file implements the LSP base protocol framing: JSON-RPC bodies
// prefixed with Content-Length headers and a blank line, in both directions.

const (
	maxFrameSize     = 64 << 20 // server outputs (big index payloads) stay bounded
	maxHeaderLineLen = 16 << 10 // a header run without a blank line must not buffer forever
)

// errFrame marks transport-level framing failures: the stream is out of
// step and the connection cannot be trusted afterwards.
var errFrame = errors.New("bad lsp frame")

// frame wraps a JSON-RPC body in the header block the base protocol expects.
func frame(body []byte) []byte {
	out := make([]byte, 0, len(body)+32)
	out = append(out, "Content-Length: "...)
	out = strconv.AppendInt(out, int64(len(body)), 10)
	out = append(out, '\r', '\n', '\r', '\n')
	return append(out, body...)
}

// readFrame parses one framed message.
//
// Header parsing is allocation-free: header lines are sliced out of the
// reader's buffer and matched/parsed in place. Only Content-Length matters;
// other headers (Content-Type) are skipped.
//
// The body buffer is intentionally not pooled or reused. rpcMessage carries
// ID/Params/Result as json.RawMessage slices aliasing that buffer, and those
// outlive readFrame (responses are handed to waiting callers, notifications
// are decoded after routing), so reusing the buffer would corrupt in-flight
// messages.
func readFrame(r *bufio.Reader) (rpcMessage, error) {
	length := 0
	for {
		line, err := readHeaderLine(r)
		if err != nil {
			return rpcMessage{}, err
		}
		line = trimCRLF(line)
		if len(line) == 0 {
			break // blank line ends the header block
		}
		if name, val, ok := cutHeaderField(line); ok && isContentLength(name) {
			if n, ok := parseHeaderInt(val); ok {
				length = n
			}
		}
	}
	if length <= 0 || length > maxFrameSize {
		return rpcMessage{}, fmt.Errorf("%w: content length %d out of range", errFrame, length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return rpcMessage{}, err
	}
	var msg rpcMessage
	if err := json.Unmarshal(buf, &msg); err != nil {
		return rpcMessage{}, fmt.Errorf("%w: %w", errFrame, err)
	}
	return msg, nil
}

// readHeaderLine reads one \n-terminated header line without allocating in the
// common case. The returned slice aliases the reader's buffer and is only
// valid until the next read — callers must consume it immediately.
func readHeaderLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadSlice('\n')
	if err == nil {
		return line, nil
	}
	if !errors.Is(err, bufio.ErrBufferFull) {
		return nil, err
	}
	// Pathological header line longer than the buffer: accumulate the chunks,
	// bounded so a hostile stream cannot grow memory forever.
	var buf []byte
	for {
		buf = append(buf, line...)
		if len(buf) > maxHeaderLineLen {
			return nil, fmt.Errorf("%w: header line exceeds %d bytes", errFrame, maxHeaderLineLen)
		}
		line, err = r.ReadSlice('\n')
		if err == nil {
			return append(buf, line...), nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

// trimCRLF removes trailing line terminators without allocating.
func trimCRLF(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

// cutHeaderField splits a "Name: value" header line on the first colon,
// trimming optional whitespace around both parts without allocating.
func cutHeaderField(line []byte) (name, val []byte, ok bool) {
	for i, ch := range line {
		if ch == ':' {
			return trimHeaderSpace(line[:i]), trimHeaderSpace(line[i+1:]), true
		}
	}
	return nil, nil, false
}

func trimHeaderSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t') {
		b = b[:len(b)-1]
	}
	return b
}

// isContentLength reports whether a header name is "Content-Length",
// case-insensitively (header names are ASCII by spec).
func isContentLength(name []byte) bool {
	const want = "content-length"
	if len(name) != len(want) {
		return false
	}
	for i := range len(want) {
		ch := name[i]
		if 'A' <= ch && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if ch != want[i] {
			return false
		}
	}
	return true
}

// parseHeaderInt parses a decimal header value without allocating. It rejects
// empty or non-numeric input and values beyond the frame size cap, mirroring
// the bounds check readFrame applies afterwards.
func parseHeaderInt(b []byte) (int, bool) {
	if len(b) == 0 {
		return 0, false
	}
	n := 0
	for _, ch := range b {
		if ch < '0' || ch > '9' {
			return 0, false
		}
		n = n*10 + int(ch-'0')
		if n > maxFrameSize {
			return 0, false
		}
	}
	return n, true
}
