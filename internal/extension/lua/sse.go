package lua

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/pulseaiclub/lug"
)

// sse performs an HTTP request and parses its Server-Sent Events stream,
// calling the Lua on_event callback for every event before it returns.
func (r *Runtime) sse(options *lug.Table, onEvent lug.Value) error {
	ctx := r.callCtx
	if ctx == nil {
		ctx = r.ctx
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if onEvent.Closure() == nil {
		return errors.New("phi.sse: on_event must be a function")
	}
	request, err := decodeSSERequest(options)
	if err != nil {
		return err
	}
	return readSSE(ctx, http.DefaultClient, request, func(event sseEvent) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		table := lug.NewTable()
		table.Set(lug.String("event"), lug.String(event.Name))
		table.Set(lug.String("data"), lug.String(event.Data))
		table.Set(lug.String("id"), lug.String(event.ID))
		_, err := lug.CallErr(r.env, onEvent, lug.TableVal(table))
		return err
	})
}

type sseRequest struct {
	URL     string
	Method  string
	Headers map[string]string
	Body    []byte
}

func decodeSSERequest(options *lug.Table) (sseRequest, error) {
	var request sseRequest
	url := options.Get(lug.String("url"))
	if !url.IsString() || url.Str() == "" {
		return sseRequest{}, errors.New("phi.sse: url is required")
	}
	request.URL = url.Str()
	if method := options.Get(lug.String("method")); method.IsString() {
		request.Method = method.Str()
	}
	if headers := options.Get(lug.String("headers")); !headers.IsNil() {
		table := headers.Table()
		if table == nil {
			return sseRequest{}, errors.New("phi.sse: headers must be a table")
		}
		request.Headers = make(map[string]string)
		for key, value, ok := table.Next(lug.Nil); ok; key, value, ok = table.Next(key) {
			if !key.IsString() || !value.IsString() {
				return sseRequest{}, errors.New("phi.sse: headers must map strings to strings")
			}
			request.Headers[key.Str()] = value.Str()
		}
	}
	if body := options.Get(lug.String("body")); !body.IsNil() {
		decoded, err := fromLua(body)
		if err != nil {
			return sseRequest{}, fmt.Errorf("phi.sse: body: %w", err)
		}
		data, err := json.Marshal(decoded)
		if err != nil {
			return sseRequest{}, fmt.Errorf("phi.sse: body: %w", err)
		}
		request.Body = data
	}
	return request, nil
}

type sseEvent struct {
	Name string
	Data string
	ID   string
}

func readSSE(
	ctx context.Context,
	client *http.Client,
	options sseRequest,
	onEvent func(sseEvent) error,
) error {
	method := options.Method
	if method == "" {
		method = http.MethodPost
	}
	var body io.Reader
	if len(options.Body) > 0 && !bytes.Equal(options.Body, []byte("null")) {
		body = bytes.NewReader(options.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, options.URL, body)
	if err != nil {
		return fmt.Errorf("sse request: %w", err)
	}
	req.Header.Set("Accept", "text/event-stream")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range options.Headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("sse request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return fmt.Errorf("sse request: HTTP %s: %s", resp.Status, strings.TrimSpace(string(text)))
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType != "text/event-stream" {
		return fmt.Errorf("sse request: Content-Type is %q, want text/event-stream", resp.Header.Get("Content-Type"))
	}
	return parseSSE(resp.Body, onEvent)
}

func parseSSE(reader io.Reader, onEvent func(sseEvent) error) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var event sseEvent
	var data []string
	dispatch := func() error {
		if len(data) == 0 {
			event = sseEvent{}
			return nil
		}
		event.Data = strings.Join(data, "\n")
		if err := onEvent(event); err != nil {
			return err
		}
		data = data[:0]
		event = sseEvent{}
		return nil
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := dispatch(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		if !found {
			value = ""
		}
		switch field {
		case "event":
			event.Name = value
		case "data":
			data = append(data, value)
		case "id":
			event.ID = value
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read sse: %w", err)
	}
	return dispatch()
}
