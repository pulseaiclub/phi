package phi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
)

func TestOversizeResponseFallbacks(t *testing.T) {
	large := make([]byte, pxb.MaxPayload+1)
	for _, typ := range []uint16{pxb.TypeCommandResponse, pxb.TypeToolDetailResult, pxb.TypeInterceptResponse} {
		var out bytes.Buffer
		e := New("test", "1")
		e.wr = pxb.NewWriter(&out)
		e.write(typ, pxb.FlagHasID, 99, large)
		require.NoError(t, e.writeErr)
		f, err := pxb.ReadFrame(&out)
		require.NoError(t, err)
		assert.Equal(t, typ, f.Type)
		assert.Equal(t, uint32(99), f.ID)
		switch typ {
		case pxb.TypeCommandResponse:
			r, err := pxb.DecodeCommandResponse(f.Body)
			require.NoError(t, err)
			assert.False(t, r.OK)
			assert.Equal(t, oversizeResponse, r.Error)
		case pxb.TypeToolDetailResult:
			r, err := pxb.DecodeToolDetailResult(f.Body)
			require.NoError(t, err)
			assert.Equal(t, oversizeResponse, r.Detail)
		case pxb.TypeInterceptResponse:
			r, err := pxb.DecodeInterceptResp(f.Body)
			require.NoError(t, err)
			assert.True(t, r.Block)
			assert.True(t, r.Cancel)
			assert.True(t, r.Stop)
			assert.Equal(t, oversizeResponse, r.Reason)
		}
	}
}

func TestConfirmByteLimit(t *testing.T) {
	e := New("test", "1")
	e.RegisterCommand("confirm", ext.Command{Handler: func(string, *ext.Context) error {
		e.Confirm("", "")
		assert.Fail(t, "handler resumed after queue overflow")
		return nil
	}})
	var in, out bytes.Buffer
	handshake(t, &in)
	inputFrame(t, &in, pxb.TypeCommandInvoked, 10, pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: "confirm"}))
	body := make([]byte, maxDeferredBytes/2+1)
	inputFrame(t, &in, pxb.TypeToolInvoke, 11, body)
	inputFrame(t, &in, pxb.TypeToolInvoke, 12, body)
	require.ErrorContains(t, e.run(&in, &out), "queue is full")
	assert.Empty(t, e.deferred)
}

func inputFrame(t *testing.T, b *bytes.Buffer, typ uint16, id uint32, body []byte) {
	t.Helper()
	require.NoError(t, pxb.WriteFrame(b, typ, pxb.FlagHasID, id, body))
}

func handshake(t *testing.T, b *bytes.Buffer) {
	inputFrame(t, b, pxb.TypeHelloAck, 0, pxb.EncodeHelloAck(pxb.HelloAck{}))
}

func outputFrames(t *testing.T, b *bytes.Buffer) []pxb.Frame {
	t.Helper()
	var frames []pxb.Frame
	for b.Len() > 0 {
		f, err := pxb.ReadFrame(b)
		require.NoError(t, err)
		frames = append(frames, f)
	}
	return frames
}

func TestConfirmReplaysRequestsSerially(t *testing.T) {
	e := New("test", "1")
	var calls []string
	e.RegisterCommand("confirm", ext.Command{Handler: func(_ string, _ *ext.Context) error {
		calls = append(calls, "confirm-start")
		require.True(t, e.Confirm("title", "message"))
		selection := e.Select(ext.SelectRequest{Title: "Model", Options: []string{"small", "large"}})
		require.Equal(t, ext.SelectReply{Index: 1, Value: "large", OK: true}, selection)
		input := e.Input(ext.InputRequest{Title: "Token", Password: true})
		require.Equal(t, ext.InputReply{Value: "secret", OK: true}, input)
		calls = append(calls, "confirm-end")
		return nil
	}})
	e.RegisterCommand(
		"queued",
		ext.Command{Handler: func(args string, _ *ext.Context) error { calls = append(calls, args); return nil }},
	)
	e.RegisterTool(
		ext.Tool{Name: "tool", Execute: func(_ context.Context, args json.RawMessage) (ext.ToolResult, error) {
			calls = append(calls, string(args))
			return ext.ToolResult{}, nil
		}, DetailFromArgs: func(args json.RawMessage) string { calls = append(calls, string(args)); return "detail" }},
	)
	e.OnToolCall(func(ext.ToolCallEvent) *ext.ToolCallResult { calls = append(calls, "intercept"); return nil })
	e.SubscribeEvent(ext.EventTurnStart, func(pxb.EventNotify) {
		calls = append(calls, "event")
	})
	var in, out bytes.Buffer
	handshake(t, &in)
	inputFrame(t, &in, pxb.TypeCommandInvoked, 10, pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: "confirm"}))
	inputFrame(
		t,
		&in,
		pxb.TypeToolInvoke,
		11,
		pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: "tool", Args: json.RawMessage(`"tool"`)}),
	)
	inputFrame(
		t,
		&in,
		pxb.TypeToolDetailInvoke,
		12,
		pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: "tool", Args: json.RawMessage(`"detail"`)}),
	)
	inputFrame(
		t,
		&in,
		pxb.TypeCommandInvoked,
		13,
		pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: "queued", Args: "queued"}),
	)
	inputFrame(t, &in, pxb.TypeIntercept, 14, pxb.EncodeInterceptReq(pxb.InterceptReq{Event: pxb.EvToolCall}))
	inputFrame(t, &in, pxb.TypeEvent, 0, pxb.EncodeEventNotify(pxb.EventNotify{Event: pxb.EvTurnStart}))
	inputFrame(t, &in, pxb.TypeHostResult, 1, pxb.EncodeHostResult(pxb.HostResult{OK: true}))
	inputFrame(t, &in, pxb.TypeHostResult, 2, pxb.EncodeHostResult(pxb.HostResult{
		OK: true, Body: `{"Index":1,"Value":"large","OK":true}`,
	}))
	inputFrame(t, &in, pxb.TypeHostResult, 3, pxb.EncodeHostResult(pxb.HostResult{
		OK: true, Body: `{"Value":"secret","OK":true}`,
	}))
	inputFrame(t, &in, pxb.TypeShutdown, 0, nil)
	require.NoError(t, e.run(&in, &out))
	assert.Equal(
		t,
		[]string{"confirm-start", "confirm-end", `"tool"`, `"detail"`, "queued", "intercept", "event"},
		calls,
	)
	frames := outputFrames(t, &out)
	var ids []uint32
	var requests []pxb.HostRequest
	for _, f := range frames {
		if f.ID >= 10 {
			ids = append(ids, f.ID)
		}
		if f.Type == pxb.TypeHostRequest {
			req, err := pxb.DecodeHostRequest(f.Body)
			require.NoError(t, err)
			requests = append(requests, req)
		}
	}
	assert.Equal(t, []uint32{10, 11, 12, 13, 14}, ids)
	require.Len(t, requests, 3)
	assert.Equal(
		t,
		[]string{"confirm", "select", "input"},
		[]string{requests[0].Method, requests[1].Method, requests[2].Method},
	)
}

func TestToolHandlerReceivesRunContextCancellation(t *testing.T) {
	e := New("test", "1")
	started := make(chan struct{})
	e.RegisterTool(ext.Tool{
		Name: "wait",
		Execute: func(ctx context.Context, _ json.RawMessage) (ext.ToolResult, error) {
			close(started)
			<-ctx.Done()
			return ext.ToolResult{}, ctx.Err()
		},
	})
	var in, out bytes.Buffer
	handshake(t, &in)
	inputFrame(t, &in, pxb.TypeToolInvoke, 11, pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: "wait"}))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- e.runContext(ctx, &in, &out) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		require.FailNow(t, "tool handler did not start")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		require.FailNow(t, "tool handler did not observe cancellation")
	}
}

func TestRunContextCancellationInterruptsBlockedInput(t *testing.T) {
	e := New("test", "1")
	in, host := io.Pipe()
	defer host.Close()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- e.runContext(ctx, in, &bytes.Buffer{}) }()

	ackDone := make(chan error, 1)
	go func() {
		ackDone <- pxb.WriteFrame(host, pxb.TypeHelloAck, 0, 0, pxb.EncodeHelloAck(pxb.HelloAck{}))
	}()
	require.NoError(t, <-ackDone)
	cancel()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		require.FailNow(t, "RunContext did not return after cancellation interrupted stdin")
	}
}

func TestInterruptibleReaderPreservesReadError(t *testing.T) {
	want := errors.New("stdin failed")
	reader, stop := interruptibleReader(t.Context(), failingReader{err: want})
	defer stop()

	_, err := reader.Read(make([]byte, 1))

	require.ErrorIs(t, err, want)
}

func TestRunContextCancellationInterruptsBlockedOutput(t *testing.T) {
	e := New("test", "1")
	var in bytes.Buffer
	handshake(t, &in)

	ctx, cancel := context.WithCancel(t.Context())
	out := &blockingWriteCloser{
		started: make(chan struct{}, 1),
		closed:  make(chan struct{}),
	}
	done := make(chan error, 1)
	go func() { done <- e.runContext(ctx, &in, out) }()

	select {
	case <-out.started:
	case <-time.After(time.Second):
		require.FailNow(t, "extension did not start writing its hello frame")
	}
	cancel()

	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(time.Second):
		require.FailNow(t, "RunContext did not return after cancellation interrupted stdout")
	}
	assert.Equal(t, int32(1), out.writes.Load(), "no later frame may follow an interrupted frame")
}

type failingReader struct {
	err error
}

func (r failingReader) Read([]byte) (int, error) {
	return 0, r.err
}

type blockingWriteCloser struct {
	started chan struct{}
	closed  chan struct{}
	writes  atomic.Int32
	once    sync.Once
}

func (w *blockingWriteCloser) Write([]byte) (int, error) {
	w.writes.Add(1)
	select {
	case w.started <- struct{}{}:
	default:
	}
	<-w.closed
	return 0, errors.New("writer closed")
}

func (w *blockingWriteCloser) Close() error {
	w.once.Do(func() { close(w.closed) })
	return nil
}

func TestConfirmShutdownAndFailureUnwindHandler(t *testing.T) {
	for _, mode := range []string{"shutdown", "eof", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			e := New("test", "1")
			resumed := false
			e.RegisterCommand("confirm", ext.Command{Handler: func(_ string, _ *ext.Context) error {
				e.Confirm("", " ")
				resumed = true
				e.Notify("info", "late")
				return nil
			}})
			var in, out bytes.Buffer
			handshake(t, &in)
			inputFrame(
				t,
				&in,
				pxb.TypeCommandInvoked,
				10,
				pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: "confirm"}),
			)
			if mode == "shutdown" {
				inputFrame(t, &in, pxb.TypeShutdown, 0, nil)
			}
			if mode == "overflow" {
				for range maxDeferredFrames + 1 {
					inputFrame(t, &in, pxb.TypeToolInvoke, 11, pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: "tool"}))
				}
			}
			err := e.run(&in, &out)
			switch mode {
			case "shutdown":
				require.NoError(t, err)
			case "eof":
				require.ErrorIs(t, err, io.EOF)
			case "overflow":
				require.ErrorContains(t, err, "queue is full")
			}
			assert.False(t, resumed)
			frames := outputFrames(t, &out)
			for _, f := range frames {
				assert.NotEqual(t, pxb.TypeCommandResponse, f.Type)
				assert.NotEqual(t, pxb.TypeNotify, f.Type)
			}
			if mode == "shutdown" {
				assert.Equal(t, pxb.TypeShutdownAck, frames[len(frames)-1].Type)
			}
		})
	}
}

func TestOversizeToolResponseKeepsIDAndConnection(t *testing.T) {
	e := New("test", "1")
	e.RegisterTool(ext.Tool{Name: "large", Execute: func(context.Context, json.RawMessage) (ext.ToolResult, error) {
		return ext.ToolResult{Content: strings.Repeat("x", pxb.MaxPayload)}, nil
	}})
	var in, out bytes.Buffer
	handshake(t, &in)
	inputFrame(t, &in, pxb.TypeToolInvoke, 42, pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: "large"}))
	inputFrame(t, &in, pxb.TypeShutdown, 0, nil)
	require.NoError(t, e.run(&in, &out))
	frames := outputFrames(t, &out)
	f := frames[len(frames)-2]
	assert.Equal(t, uint32(42), f.ID)
	assert.Equal(t, pxb.FlagHasID, f.Flags)
	r, err := pxb.DecodeToolResult(f.Body)
	require.NoError(t, err)
	assert.True(t, r.IsError)
	assert.Contains(t, r.Error, "exceeds PXB maximum")
	assert.Equal(t, pxb.TypeShutdownAck, frames[len(frames)-1].Type)
}

type failingWriter struct {
	target uint16
	err    error
}

func (w failingWriter) Write(b []byte) (int, error) {
	if len(b) >= pxb.HeaderSize {
		h, err := pxb.DecodeHeader(b)
		if err == nil && h.Type == w.target {
			return 0, w.err
		}
	}
	return len(b), nil
}

func TestRunPropagatesWriteFailures(t *testing.T) {
	for _, typ := range []uint16{pxb.TypeCommandResponse, pxb.TypeToolResult, pxb.TypeToolDetailResult, pxb.TypeInterceptResponse, pxb.TypeShutdownAck, pxb.TypeHostRequest, pxb.TypeNotify} {
		t.Run(string(rune(typ)), func(t *testing.T) {
			e := New("test", "1")
			e.RegisterCommand("confirm", ext.Command{Handler: func(_ string, _ *ext.Context) error {
				if typ == pxb.TypeNotify {
					e.Notify("info", "msg")
				} else {
					e.Confirm("", "")
				}
				return nil
			}})
			var in bytes.Buffer
			handshake(t, &in)
			switch typ {
			case pxb.TypeCommandResponse:
				inputFrame(
					t,
					&in,
					pxb.TypeCommandInvoked,
					5,
					pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: "missing"}),
				)
			case pxb.TypeToolResult:
				inputFrame(t, &in, pxb.TypeToolInvoke, 5, pxb.EncodeToolInvoke(pxb.ToolInvoke{}))
			case pxb.TypeToolDetailResult:
				inputFrame(t, &in, pxb.TypeToolDetailInvoke, 5, pxb.EncodeToolInvoke(pxb.ToolInvoke{}))
			case pxb.TypeInterceptResponse:
				inputFrame(t, &in, pxb.TypeIntercept, 5, pxb.EncodeInterceptReq(pxb.InterceptReq{}))
			case pxb.TypeShutdownAck:
				inputFrame(t, &in, pxb.TypeShutdown, 0, nil)
			default:
				inputFrame(
					t,
					&in,
					pxb.TypeCommandInvoked,
					5,
					pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: "confirm"}),
				)
			}
			want := errors.New("broken transport")
			require.ErrorIs(t, e.run(&in, failingWriter{target: typ, err: want}), want)
		})
	}
}
