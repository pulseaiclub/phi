package stdio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/transport"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/version"
)

const (
	handshakeTimeout = 5 * time.Second
	rpcTimeout       = 30 * time.Second
	rpcTimeoutMax    = 3600 * time.Second // matches bash tool upper bound
	shutdownWait     = 2 * time.Second
)

// Transport is one extension subprocess speaking PXB over stdin/stdout. It
// implements transport.Transport; the extension kernel never names this type.
type Transport struct {
	Manifest loader.Manifest
	Dir      string
	LogPath  string
	ctx      context.Context

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	logFile *os.File

	wr *pxb.Writer
	rd *pxb.Reader

	cmds      []pxb.RegisterCommand
	tools     []pxb.RegisterTool
	models    []pxb.RegisterModel
	events    map[uint16]struct{}
	intercept map[uint16]struct{}

	mu       sync.Mutex
	nextID   atomic.Uint32
	pending  map[uint32]chan frameResult
	streams  map[uint32]*modelStream
	closed   atomic.Bool
	stopOnce sync.Once

	// sink is read by readLoop (spontaneous frames) and by RPC callers
	// (CommandResponse notify) while the host may re-wire it — a session switch
	// or a hot swap rebinds it on a live process, so it needs a real barrier.
	sink atomic.Pointer[transport.HostSink]
}

// SetHostSink implements transport.Transport.
func (t *Transport) SetHostSink(sink transport.HostSink) {
	t.sink.Store(&sink)
}

// hostSink returns the installed sink, if any.
func (t *Transport) hostSink() (transport.HostSink, bool) {
	sink := t.sink.Load()
	if sink == nil || *sink == nil {
		return nil, false
	}
	return *sink, true
}

type frameResult struct {
	frame pxb.Frame
	err   error
}

// streamFrame is one ModelStreamEvent delivery or a stream-fatal error.
type streamFrame struct {
	ev  pxb.ModelStreamEvent
	err error
}

// modelStream is one in-flight ModelInvoke stream. The frame channel is never
// closed — termination is signaled via done — so a sender that fetched the
// stream before an abandon can never send on (or close) a closed channel.
type modelStream struct {
	mu     sync.Mutex
	closed bool
	done   chan struct{}
	ch     chan streamFrame
}

func newModelStream() *modelStream {
	return &modelStream{
		done: make(chan struct{}),
		ch:   make(chan streamFrame, streamBuffer),
	}
}

// push delivers a frame unless the stream was abandoned; it never blocks on a
// closed target. After done is signaled, queued-but-unread frames are dropped
// for late senders and drained by the consumer.
func (s *modelStream) push(fr streamFrame) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	select {
	case s.ch <- fr:
	case <-s.done:
	}
}

// close ends the stream once. It never blocks on a slow consumer.
func (s *modelStream) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.done)
}

// Start launches manifest.Exec and completes the PXB handshake.
func Start(ctx context.Context, m loader.Manifest, dir, logDir, cwd, sessionID string) (t *Transport, err error) {
	if m.Exec == "" {
		return nil, errors.New("extension: empty exec")
	}
	execPath := m.Exec
	if !filepath.IsAbs(execPath) {
		execPath = filepath.Join(dir, execPath)
	}
	if st, err := os.Stat(execPath); err != nil {
		return nil, fmt.Errorf("extension %q: exec %s: %w", m.Name, execPath, err)
	} else if st.IsDir() {
		return nil, fmt.Errorf("extension %q: exec %s is a directory", m.Name, execPath)
	}

	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, err
	}
	logPath := filepath.Join(logDir, "ext-"+m.Name+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer func() {
		if t == nil {
			_ = logFile.Close()
		}
	}()

	cmd := exec.CommandContext(ctx, execPath, m.Args...)
	cmd.Dir = dir
	cmd.Stderr = logFile
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer func() {
		if t == nil {
			_ = stdin.Close()
			_ = stdout.Close()
		}
	}()
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("extension %q: start: %w", m.Name, err)
	}

	t = &Transport{
		Manifest:  m,
		Dir:       dir,
		LogPath:   logPath,
		ctx:       ctx,
		cmd:       cmd,
		stdin:     stdin,
		stdout:    stdout,
		logFile:   logFile,
		wr:        pxb.NewWriter(stdin),
		rd:        pxb.NewReader(stdout),
		events:    make(map[uint16]struct{}),
		intercept: make(map[uint16]struct{}),
		pending:   make(map[uint32]chan frameResult),
		streams:   make(map[uint32]*modelStream),
	}

	hsCtx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	if err := t.handshake(hsCtx, cwd, sessionID); err != nil {
		_ = t.Close()
		return nil, err
	}
	go t.readLoop()
	return t, nil
}

func (t *Transport) handshake(ctx context.Context, cwd, sessionID string) error {
	f, err := t.readFrame(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return fmt.Errorf("extension %q: hello timeout", t.Manifest.Name)
		}
		return fmt.Errorf("extension %q: read hello: %w", t.Manifest.Name, err)
	}
	if f.Type != pxb.TypeHello {
		return fmt.Errorf("extension %q: first frame type %d want hello", t.Manifest.Name, f.Type)
	}
	hello, err := pxb.DecodeHello(pxb.CloneBody(f))
	if err != nil {
		return fmt.Errorf("extension %q: decode hello: %w", t.Manifest.Name, err)
	}
	if hello.Name != "" && hello.Name != t.Manifest.Name {
		debuglog.Logf("extension: manifest name %q != hello name %q", t.Manifest.Name, hello.Name)
	}
	if hello.Protocol != 0 && hello.Protocol != pxb.ProtocolVersion {
		return fmt.Errorf(
			"extension %q: protocol %d unsupported (want %d)",
			t.Manifest.Name,
			hello.Protocol,
			pxb.ProtocolVersion,
		)
	}
	// Extensions advertising CapLargeFrames accept ModelInvoke frames past the
	// 16 MiB default — full conversation histories get big. Older extensions
	// keep the default cap and fail exactly as before.
	if hello.Caps&pxb.CapLargeFrames != 0 {
		t.wr.SetMaxPayload(pxb.MaxStreamPayload)
	}

	ack := pxb.EncodeHelloAck(pxb.HelloAck{
		Protocol:     pxb.ProtocolVersion,
		PhiVersion:   version.Version,
		Cwd:          cwd,
		SessionID:    sessionID,
		ExtensionDir: t.Dir,
	})
	if err := t.write(ctx, pxb.TypeHelloAck, 0, 0, ack); err != nil {
		return err
	}

	for {
		frame, err := t.readFrame(ctx)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return fmt.Errorf("extension %q: registration timeout", t.Manifest.Name)
			}
			return fmt.Errorf("extension %q: registration: %w", t.Manifest.Name, err)
		}
		body := pxb.CloneBody(frame)
		switch frame.Type {
		case pxb.TypeRegisterCommand:
			rc, err := pxb.DecodeRegisterCommand(body)
			if err != nil {
				return err
			}
			t.cmds = append(t.cmds, rc)
		case pxb.TypeRegisterTool:
			rt, err := pxb.DecodeRegisterTool(body)
			if err != nil {
				return err
			}
			t.tools = append(t.tools, rt)
		case pxb.TypeRegisterModel:
			rm, err := pxb.DecodeRegisterModel(body)
			if err != nil {
				return err
			}
			if rm.Name == "" {
				return fmt.Errorf("extension %q: register model with empty name", t.Manifest.Name)
			}
			if rm.Conn != pxb.ConnDirect && rm.Conn != pxb.ConnExt {
				return fmt.Errorf(
					"extension %q: model %q: unknown conn %q (want %q or %q)",
					t.Manifest.Name, rm.Name, rm.Conn, pxb.ConnDirect, pxb.ConnExt,
				)
			}
			t.models = append(t.models, rm)
		case pxb.TypeSubscribe:
			sub, err := pxb.DecodeSubscribe(body)
			if err != nil {
				return err
			}
			for _, e := range sub.Events {
				t.events[e] = struct{}{}
			}
			for _, e := range sub.Intercept {
				t.intercept[e] = struct{}{}
			}
		case pxb.TypeReady:
			return nil
		default:
			return fmt.Errorf("extension %q: unexpected frame %d before ready", t.Manifest.Name, frame.Type)
		}
	}
}

// readFrame reads one frame, aborting when ctx is done.
func (t *Transport) readFrame(ctx context.Context) (pxb.Frame, error) {
	type result struct {
		f   pxb.Frame
		err error
	}
	ch := make(chan result, 1)
	go func() {
		f, err := t.rd.Read()
		ch <- result{f: f, err: err}
	}()
	select {
	case <-ctx.Done():
		return pxb.Frame{}, ctx.Err()
	case r := <-ch:
		return r.f, r.err
	}
}

func (t *Transport) readLoop() {
	for {
		f, err := t.rd.Read()
		if err != nil {
			t.terminate()
			return
		}
		body := pxb.CloneBody(f)
		f.Body = body
		if f.Flags&pxb.FlagHasID != 0 && isResponseType(f.Type) {
			t.mu.Lock()
			ch, ok := t.pending[f.ID]
			if ok {
				delete(t.pending, f.ID)
			}
			t.mu.Unlock()
			if ok {
				ch <- frameResult{frame: f}
				continue
			}
		}
		switch f.Type {
		case pxb.TypeModelStream:
			t.deliverStream(f)
		case pxb.TypeNotify:
			n, err := pxb.DecodeNotify(f.Body)
			if err != nil {
				debuglog.Logf("extension %q: notify decode: %v", t.Manifest.Name, err)
				continue
			}
			if sink, ok := t.hostSink(); ok {
				sink.Notify(n)
			}
		case pxb.TypeHostRequest:
			req, err := pxb.DecodeHostRequest(f.Body)
			if err != nil {
				debuglog.Logf("extension %q: host request decode: %v", t.Manifest.Name, err)
				continue
			}
			if sink, ok := t.hostSink(); ok {
				sink.HostRequest(f.ID, f.Flags&pxb.FlagHasID != 0, req)
			}
		case pxb.TypeShutdownAck:
			return
		default:
			debuglog.Logf("extension %q: unsolicited frame type %d", t.Manifest.Name, f.Type)
		}
	}
}

func (t *Transport) failPending(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, ch := range t.pending {
		ch <- frameResult{err: err}
		delete(t.pending, id)
	}
}

// failStreams ends every in-flight model stream on process death. Streams are
// detached from the map under the lock; close happens outside it, so a slow
// or stuck consumer cannot wedge the teardown. Consumers report the failure
// themselves from drain: done with no terminal frame + a closed proc.
func (t *Transport) failStreams() {
	t.mu.Lock()
	detached := make([]*modelStream, 0, len(t.streams))
	for id, s := range t.streams {
		detached = append(detached, s)
		delete(t.streams, id)
	}
	t.mu.Unlock()
	for _, s := range detached {
		s.close()
	}
}

// deliverStream routes one ModelStreamEvent to its waiting consumer. The
// invoke frame ID is the correlation key; done/error end the stream.
func (t *Transport) deliverStream(f pxb.Frame) {
	if f.Flags&pxb.FlagHasID == 0 {
		debuglog.Logf("extension %q: model stream frame without id", t.Manifest.Name)
		return
	}
	t.mu.Lock()
	s, ok := t.streams[f.ID]
	if !ok {
		t.mu.Unlock()
		// Abandoned stream (cancel or consumer stop): drop quietly — the
		// extension is allowed to keep producing until it sees the cancel.
		return
	}
	ev, err := pxb.DecodeModelStreamEvent(f.Body)
	if err != nil || ev.Type == "done" || ev.Type == "error" {
		delete(t.streams, f.ID)
	}
	t.mu.Unlock()
	if err != nil {
		s.push(streamFrame{err: fmt.Errorf("extension %q: model stream event: %w", t.Manifest.Name, err)})
		s.close()
		return
	}
	s.push(streamFrame{ev: ev})
	if ev.Type == "done" || ev.Type == "error" {
		s.close()
	}
}

// deregStream removes a stream registration (idempotent).
func (t *Transport) deregStream(id uint32) {
	t.mu.Lock()
	s, ok := t.streams[id]
	if ok {
		delete(t.streams, id)
	}
	t.mu.Unlock()
	if ok {
		s.close()
	}
}

// cancelModel abandons a stream and asks the extension to stop. Cancel is
// best-effort: an extension that never reads it runs to completion and its
// late frames are dropped, so cancellation must never kill the process.
func (t *Transport) cancelModel(id uint32) {
	t.deregStream(id)
	if err := t.write(t.ownerContext(), pxb.TypeModelCancel, pxb.FlagHasID, id, nil); err != nil {
		debuglog.Logf("extension %q: model cancel: %v", t.Manifest.Name, err)
	}
}

// StreamModel invokes an ext-served model (Conn "ext") and yields the
// ModelStreamEvent frames as they arrive, correlated by the invoke frame ID.
// Unlike RPC waits this never uses watch(): canceling the context abandons
// the stream and sends a best-effort ModelCancel instead of terminating the
// extension, which may be mid-flight for an unrelated request.
func (t *Transport) StreamModel(
	ctx context.Context,
	req pxb.ModelInvoke,
) iter.Seq2[pxb.ModelStreamEvent, error] {
	return func(yield func(pxb.ModelStreamEvent, error) bool) {
		if t == nil || t.closed.Load() {
			yield(pxb.ModelStreamEvent{}, errors.New("extension: process closed"))
			return
		}
		id := t.nextID.Add(1)
		s := newModelStream()
		t.mu.Lock()
		if t.closed.Load() {
			t.mu.Unlock()
			yield(pxb.ModelStreamEvent{}, errors.New("extension: process closed"))
			return
		}
		t.streams[id] = s
		t.mu.Unlock()

		// The invoke write is ctx-aware: a wedged extension must not turn an
		// Esc into an unkillable turn. The writer serializes concurrent writes,
		// so this races other RPC frames safely.
		body := pxb.EncodeModelInvoke(req)
		writeDone := make(chan error, 1)
		go func() { writeDone <- t.wr.Write(pxb.TypeModelInvoke, pxb.FlagHasID, id, body) }()
		select {
		case <-ctx.Done():
			t.cancelModel(id)
			return
		case err := <-writeDone:
			if err != nil {
				t.deregStream(id)
				t.terminate()
				yield(pxb.ModelStreamEvent{}, err)
				return
			}
		}

		for {
			select {
			case <-ctx.Done():
				t.cancelModel(id)
				return
			case fr := <-s.ch:
				if fr.err != nil {
					yield(pxb.ModelStreamEvent{}, fr.err)
					return
				}
				if !yield(fr.ev, nil) {
					t.cancelModel(id)
					return
				}
			case <-s.done:
				// The stream was closed (terminal frame, abandon, or process
				// death). Drain whatever already landed in the buffer — done
				// and the last frame race through separate channels.
				for {
					select {
					case fr := <-s.ch:
						if fr.err != nil {
							yield(pxb.ModelStreamEvent{}, fr.err)
							return
						}
						if !yield(fr.ev, nil) {
							t.cancelModel(id)
							return
						}
					default:
						if t.closed.Load() {
							yield(pxb.ModelStreamEvent{}, errors.New("extension: process closed"))
						}
						return
					}
				}
			}
		}
	}
}

// streamBuffer decouples the frame pump from the consumer so a slow turn
// render cannot stall every RPC on this extension.
const streamBuffer = 64

func isResponseType(typ uint16) bool {
	switch typ {
	case pxb.TypeCommandResponse, pxb.TypeToolResult, pxb.TypeInterceptResponse, pxb.TypeToolDetailResult:
		return true
	default:
		return false
	}
}

func (t *Transport) rpc(ctx context.Context, typ uint16, body []byte, want uint16) (pxb.Frame, error) {
	return t.rpcWait(ctx, typ, body, want, 0)
}

// rpcWait is rpc with an optional per-call wait override (0 = host default).
// When override > 0, the wait is clamp(override) capped by any ctx deadline.
// When override == 0, legacy behavior: ctx deadline replaces the default if set.
func (t *Transport) rpcWait(
	ctx context.Context,
	typ uint16,
	body []byte,
	want uint16,
	override time.Duration,
) (pxb.Frame, error) {
	if t.closed.Load() {
		return pxb.Frame{}, errors.New("extension: process closed")
	}
	if err := ctx.Err(); err != nil {
		return pxb.Frame{}, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, rpcWaitDuration(ctx, override))
	defer cancel()
	stop := t.watch(waitCtx)
	defer stop()
	id := t.nextID.Add(1)
	ch := make(chan frameResult, 1)
	t.mu.Lock()
	if t.closed.Load() {
		t.mu.Unlock()
		return pxb.Frame{}, errors.New("extension: process closed")
	}
	t.pending[id] = ch
	t.mu.Unlock()

	if err := t.wr.Write(typ, pxb.FlagHasID, id, body); err != nil {
		t.terminate()
		if waitCtx.Err() != nil {
			return pxb.Frame{}, waitCtx.Err()
		}
		return pxb.Frame{}, err
	}

	select {
	case <-waitCtx.Done():
		t.terminate()
		return pxb.Frame{}, waitCtx.Err()
	case res := <-ch:
		if res.err != nil {
			if waitCtx.Err() != nil {
				return pxb.Frame{}, waitCtx.Err()
			}
			return pxb.Frame{}, res.err
		}
		if want != 0 && res.frame.Type != want {
			return pxb.Frame{}, fmt.Errorf(
				"extension %q: rpc reply type %d want %d",
				t.Manifest.Name,
				res.frame.Type,
				want,
			)
		}
		return res.frame, nil
	}
}

func rpcWaitDuration(ctx context.Context, override time.Duration) time.Duration {
	wait := rpcTimeout
	if override > 0 {
		wait = min(override, rpcTimeoutMax)
	}
	if d, ok := ctx.Deadline(); ok {
		rem := time.Until(d)
		if override > 0 {
			wait = min(wait, rem)
		} else {
			wait = rem
		}
	}
	if wait <= 0 {
		return time.Millisecond
	}
	return wait
}

func (t *Transport) toolRPCTimeout(name string) time.Duration {
	for _, tool := range t.tools {
		if tool.Name == name && tool.TimeoutSec > 0 {
			return time.Duration(tool.TimeoutSec) * time.Second
		}
	}
	return 0
}

// CallTool invokes a registered tool.
func (t *Transport) CallTool(ctx context.Context, name string, args json.RawMessage) (ext.ToolResult, error) {
	body := pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: name, Args: args})
	f, err := t.rpcWait(ctx, pxb.TypeToolInvoke, body, pxb.TypeToolResult, t.toolRPCTimeout(name))
	if err != nil {
		return ext.ToolResult{}, err
	}
	tr, err := pxb.DecodeToolResult(f.Body)
	if err != nil {
		return ext.ToolResult{}, err
	}
	if tr.IsError {
		if tr.Error == "" {
			tr.Error = tr.Content
		}
		res := ext.ToolResult{Content: tr.Content, Detail: tr.Detail, Output: tr.Output, Expanded: tr.Expanded}
		return res, errors.New(tr.Error)
	}
	return ext.ToolResult{Content: tr.Content, Detail: tr.Detail, Output: tr.Output, Expanded: tr.Expanded}, nil
}

// CallToolDetail asks the extension for a one-line TUI detail for raw args.
// Uses the default RPC budget (not the tool's TimeoutSec); detail must be cheap.
func (t *Transport) CallToolDetail(ctx context.Context, name string, args json.RawMessage) (string, error) {
	body := pxb.EncodeToolInvoke(pxb.ToolInvoke{Name: name, Args: args})
	f, err := t.rpcWait(ctx, pxb.TypeToolDetailInvoke, body, pxb.TypeToolDetailResult, 0)
	if err != nil {
		return "", err
	}
	tr, err := pxb.DecodeToolDetailResult(f.Body)
	if err != nil {
		return "", err
	}
	return tr.Detail, nil
}

// CallCommand runs a slash command.
func (t *Transport) CallCommand(ctx context.Context, name, args string) (pxb.CommandResponse, error) {
	body := pxb.EncodeCommandInvoked(pxb.CommandInvoked{Name: name, Args: args})
	f, err := t.rpc(ctx, pxb.TypeCommandInvoked, body, pxb.TypeCommandResponse)
	if err != nil {
		return pxb.CommandResponse{}, err
	}
	resp, err := pxb.DecodeCommandResponse(f.Body)
	if err != nil {
		return pxb.CommandResponse{}, err
	}
	if resp.Notify != "" {
		if sink, ok := t.hostSink(); ok {
			sink.Notify(pxb.NotifyMsg{Level: "info", Message: resp.Notify})
		}
	}
	return resp, nil
}

// Intercept runs a request/response intercept for subscribed events.
func (t *Transport) Intercept(ctx context.Context, req pxb.InterceptReq) (pxb.InterceptResp, error) {
	if _, ok := t.intercept[req.Event]; !ok {
		return pxb.InterceptResp{}, nil
	}
	body := pxb.EncodeInterceptReq(req)
	f, err := t.rpc(ctx, pxb.TypeIntercept, body, pxb.TypeInterceptResponse)
	if err != nil {
		return pxb.InterceptResp{}, err
	}
	return pxb.DecodeInterceptResp(f.Body)
}

// Emit sends a fire-and-forget event when subscribed.
func (t *Transport) Emit(ctx context.Context, ev pxb.EventNotify) {
	if t.closed.Load() {
		return
	}
	if _, ok := t.events[ev.Event]; !ok {
		return
	}
	body := pxb.EncodeEventNotify(ev)
	if err := t.write(ctx, pxb.TypeEvent, 0, 0, body); err != nil {
		debuglog.Logf("extension %q: emit: %v", t.Manifest.Name, err)
	}
}

// PushSessionMeta sends cwd/session identity to the child.
func (t *Transport) PushSessionMeta(ctx context.Context, sessionID, cwd string) {
	if t.closed.Load() {
		return
	}
	body := pxb.EncodeSessionMeta(pxb.SessionMeta{SessionID: sessionID, Cwd: cwd})
	if err := t.write(ctx, pxb.TypeSessionMeta, 0, 0, body); err != nil {
		debuglog.Logf("extension %q: session meta: %v", t.Manifest.Name, err)
	}
}

// ReplyHost sends a HostResult for a prior HostRequest.
func (t *Transport) ReplyHost(ctx context.Context, id uint32, res pxb.HostResult) {
	if t.closed.Load() {
		return
	}
	if err := t.write(
		ctx,
		pxb.TypeHostResult,
		pxb.FlagHasID,
		id,
		pxb.EncodeHostResult(res),
	); err != nil {
		debuglog.Logf("extension %q: host result: %v", t.Manifest.Name, err)
	}
}

// PushEvent sends a lifecycle event regardless of Subscribe (pane actions, …).
func (t *Transport) PushEvent(ev pxb.EventNotify) {
	if t.closed.Load() {
		return
	}
	body := pxb.EncodeEventNotify(ev)
	if err := t.write(t.ownerContext(), pxb.TypeEvent, 0, 0, body); err != nil {
		debuglog.Logf("extension %q: push event: %v", t.Manifest.Name, err)
	}
}

func (t *Transport) ownerContext() context.Context {
	if t.ctx != nil {
		return t.ctx
	}
	// Manually constructed transports in package tests have no process owner.
	return context.Background()
}

// WantsIntercept implements Transport.
func (t *Transport) WantsIntercept(code uint16) bool {
	_, ok := t.intercept[code]
	return ok
}

// WantsEvent implements Transport.
func (t *Transport) WantsEvent(code uint16) bool {
	_, ok := t.events[code]
	return ok
}

// watch covers synchronous writes as well as response waits. Cancellation kills
// and reaps the entire extension: older Go/Rust peers cannot cancel an in-flight
// operation. All concurrent calls fail and the extension must be restarted.
func (t *Transport) watch(ctx context.Context) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		t.terminate()
		close(done)
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}

func (t *Transport) write(ctx context.Context, typ, flags uint16, id uint32, body []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t.closed.Load() {
		return errors.New("extension: process closed")
	}
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	stop := t.watch(ctx)
	defer stop()
	if err := t.wr.Write(typ, flags, id, body); err != nil {
		t.terminate()
		return err
	}
	return ctx.Err()
}

// kill closes pipes independently of the writer lock, releasing blocked sends.
func (t *Transport) kill() {
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	if t.stdin != nil {
		_ = t.stdin.Close()
	}
	if t.stdout != nil {
		_ = t.stdout.Close()
	}
}

func (t *Transport) terminate() {
	t.closed.Store(true)
	t.kill()
	t.finish(false)
}

func (t *Transport) finish(graceful bool) {
	t.stopOnce.Do(func() {
		t.closed.Store(true)
		t.failPending(errors.New("extension: process closed"))
		t.failStreams()
		if graceful {
			// Start the kill budget before writing: the child may no longer read.
			timer := time.AfterFunc(shutdownWait, t.kill)
			defer timer.Stop()
			_ = t.wr.Write(pxb.TypeShutdown, 0, 0, nil)
		}
		if t.cmd != nil {
			_ = t.cmd.Wait()
		}
		t.kill()
		if t.logFile != nil {
			_ = t.logFile.Close()
		}
	})
}

// Close asks the child to shut down within a bounded budget and reaps it.
func (t *Transport) Close() error {
	if t != nil {
		t.finish(true)
	}
	return nil
}

// Closed reports whether the subprocess is gone — shut down by the host or
// exited on its own (readLoop error, crash). A dead process keeps its
// registration data but can no longer serve RPCs, so callers use this to avoid
// advertising a healthy extension that is actually gone.
func (t *Transport) Closed() bool {
	return t.closed.Load()
}

// Tools returns tools registered during handshake (copy).
func (t *Transport) Tools() []pxb.RegisterTool {
	out := make([]pxb.RegisterTool, len(t.tools))
	copy(out, t.tools)
	return out
}

// Commands returns slash commands registered during handshake (copy).
func (t *Transport) Commands() []pxb.RegisterCommand {
	out := make([]pxb.RegisterCommand, len(t.cmds))
	copy(out, t.cmds)
	return out
}

// Models returns models registered during handshake (copy).
func (t *Transport) Models() []pxb.RegisterModel {
	out := make([]pxb.RegisterModel, len(t.models))
	copy(out, t.models)
	return out
}

// HasCommand reports whether the extension registered a command with this name.
func (t *Transport) HasCommand(name string) bool {
	for _, c := range t.cmds {
		if c.Name == name {
			return true
		}
	}
	return false
}
