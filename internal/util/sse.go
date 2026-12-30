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
		var plain []byte // the lines since the last payload that are not SSE
		for scanner.Scan() {
			line := scanner.Bytes()
			if !bytes.HasPrefix(line, prefix) {
				if !isSSELine(line) && len(plain) < MaxSSETokenSize {
					plain = append(append(plain, line...), '\n')
				}
				continue
			}
			if !yieldJSONErrors(plain, yield) {
				return
			}
			plain = plain[:0]
			data := line[len(prefix):]
			if len(data) > 0 && data[0] == ' ' {
				data = data[1:]
			}
			if !yield(data, nil) {
				return
			}
		}
		// Before the read error: a provider that fails may also cut the connection.
		if !yieldJSONErrors(plain, yield) {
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

// yieldJSONErrors yields the JSON objects at the start of plain that have an
// "error" that is not null, and reports whether to go on. Other empty values are
// left to the caller, as in an event. An object after other text does not count:
// it may be a part of JSON that is broken or cut off.
func yieldJSONErrors(plain []byte, yield func([]byte, error) bool) bool {
	if len(plain) == 0 {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	for start := int64(0); ; start = dec.InputOffset() {
		var obj struct {
			Error any `json:"error"`
		}
		if dec.Decode(&obj) != nil {
			return true
		}
		if obj.Error != nil && !yield(bytes.TrimSpace(plain[start:dec.InputOffset()]), nil) {
			return false
		}
	}
}
