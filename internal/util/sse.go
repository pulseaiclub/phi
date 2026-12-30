package util

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"sync"
)

// SSE constants used by the event-stream parser.
const (
	ContentEventStream = "text/event-stream"
	sseDataPrefix      = "data:"
	MaxSSETokenSize    = 10 * 1024 * 1024
	SSEBufferSize      = 64 * 1024
)

var sseBufferPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 0, SSEBufferSize)
		return &buf
	},
}

// ParseDataStream yields SSE data: payloads from an event-stream body. A
// provider that fails after the HTTP 200 may send its error as plain JSON,
// without data:, so such an object is yielded like a payload.
func ParseDataStream(body io.Reader) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		scanner := bufio.NewScanner(body)
		bufPtr := sseBufferPool.Get().(*[]byte)
		defer func() {
			*bufPtr = (*bufPtr)[:0]
			sseBufferPool.Put(bufPtr)
		}()
		scanner.Buffer(*bufPtr, MaxSSETokenSize)

		prefix := []byte(sseDataPrefix)
		// plain collects the lines that are not SSE, up to the next payload or to
		// a line that starts with "{": a new object, since nested ones are indented.
		var plain []byte
		for scanner.Scan() {
			line := scanner.Bytes()
			isData := bytes.HasPrefix(line, prefix)
			if isData || bytes.HasPrefix(line, []byte("{")) {
				if obj := jsonError(plain); obj != nil && !yield(obj, nil) {
					return
				}
				plain = plain[:0]
			}
			if !isData {
				if !isSSELine(line) && len(plain) < MaxSSETokenSize {
					plain = append(append(plain, line...), '\n')
				}
				continue
			}
			data := line[len(prefix):]
			if len(data) > 0 && data[0] == ' ' {
				data = data[1:]
			}
			if !yield(data, nil) {
				return
			}
		}
		// Before the read error: a provider that fails may also cut the connection.
		if obj := jsonError(plain); obj != nil && !yield(obj, nil) {
			return
		}
		if err := scanner.Err(); err != nil {
			yield(nil, fmt.Errorf("SSE stream error: %w", err))
		}
	}
}

// isSSELine reports whether line is part of the event-stream format: blank, a
// comment, or one of its fields.
func isSSELine(line []byte) bool {
	field, _, _ := bytes.Cut(line, []byte(":"))
	switch string(field) {
	case "", "data", "event", "id", "retry":
		return true
	}
	return false
}

// jsonError returns the JSON object at the start of plain if it has an "error"
// that is not null, else nil. Other empty values are left to the caller, as in
// an event.
func jsonError(plain []byte) []byte {
	if len(plain) == 0 {
		return nil
	}
	var obj struct {
		Error any `json:"error"`
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	_ = dec.Decode(&obj)
	if obj.Error == nil {
		return nil
	}
	return plain[:dec.InputOffset()]
}
