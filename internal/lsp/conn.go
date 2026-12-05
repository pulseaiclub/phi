package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/pulseaiclub/phi/internal/debuglog"
)

const (
	// writeQueueCap bounds how many unsent messages may pile up behind a slow
	// server. A full queue applies backpressure to the sender (write blocks)
	// instead of growing memory without bound.
	writeQueueCap = 256
	// shutdownTimeout bounds the shutdown request; the process kill below is
	// the real guarantee.
	shutdownTimeout = 2 * time.Second
	// exitFlushWait is how long the exit notification may take to flush. 200ms
	// is plenty for a live server; a hung one cannot trap close.
	exitFlushWait = 200 * time.Millisecond
	// killGrace is the SIGKILL grace after stdin close.
	killGrace = time.Second
)

// writeReq is one framed message handed to the dedicated writer goroutine.
// res is buffered(1) so the writer never blocks delivering the result.
type writeReq struct {
	body []byte
	res  chan error
}

// conn is the JSON-RPC connection to one language server process: framed
// stdio transport, request correlation, and replies to server-initiated
// requests. It knows nothing about documents or queries; the owner routes
// server-initiated traffic through the onNotify and onRequest hooks given at
// construction.
//
// The mutex is never held across pipe I/O: all writes go through a dedicated
// writer goroutine, so a stalled server cannot wedge every other caller on
// this connection. Once the server dies (process exit, broken pipe, framing
// error) the connection fails fast with the cause.
type conn struct {
	name string // server name, for error messages and logs

	onNotify  func(method string, params json.RawMessage)
	onRequest func(id json.RawMessage, method string, params json.RawMessage)

	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader

	// mu guards the fields below (RWMutex so hot read paths do not serialize
	// against each other).
	mu      sync.RWMutex
	nextID  int64
	pending map[int64]chan rpcMessage
	dead    error

	// writeCh feeds the dedicated writer goroutine. It is created with the
	// connection (never closed: closing it would race with concurrent
	// senders, since send-on-closed panics) and drained+abandoned on fail().
	writeCh chan writeReq
	// deadCh is closed by fail(); it unblocks senders stuck enqueueing and
	// tells the writer to drain with errors and exit.
	deadCh chan struct{}

	failOnce  sync.Once
	closeOnce sync.Once
}

// spawnStdio starts the server process described by argv in dir and returns
// its stdio as an open transport. On failure any opened pipe is closed.
func spawnStdio(name string, argv []string, dir string) (io.WriteCloser, *bufio.Reader, *exec.Cmd, error) {
	//nolint:gosec,noctx // G204: server argv comes from the local registry or config; lifetime owned by conn.close/Kill
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stderr = &stderrLog{name: name}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, nil, nil, fmt.Errorf("spawn %s: %w", name, err)
	}
	return stdin, bufio.NewReaderSize(stdout, 64<<10), cmd, nil
}

// newConn composes a connection over an already-open transport and starts
// the reader and writer goroutines; by the time it returns, requests can be
// sent. The routing hooks are required: a server-initiated request that is
// never answered can stall the server. cmd may be nil when the transport is
// hand-wired (tests); otherwise the process is reaped on exit and its death
// fails the connection.
func newConn(
	name string,
	in io.WriteCloser,
	out *bufio.Reader,
	cmd *exec.Cmd,
	onNotify func(method string, params json.RawMessage),
	onRequest func(id json.RawMessage, method string, params json.RawMessage),
) *conn {
	c := &conn{
		name:      name,
		onNotify:  onNotify,
		onRequest: onRequest,
		in:        in,
		out:       out,
		cmd:       cmd,
		pending:   map[int64]chan rpcMessage{},
		writeCh:   make(chan writeReq, writeQueueCap),
		deadCh:    make(chan struct{}),
	}
	go c.writeLoop()
	go c.readLoop()
	if cmd != nil {
		// Reap the process so it does not linger as a zombie after exit,
		// then mark the connection dead: every waiting call unblocks with
		// the cause.
		go func() {
			_ = cmd.Wait()
			c.fail(fmt.Errorf("%s exited", name))
		}()
	}
	return c
}

// writeLoop is the single goroutine that touches the server's stdin. One
// writer means frames cannot interleave, and no caller ever holds c.mu while
// blocked in a pipe write.
func (c *conn) writeLoop() {
	for {
		select {
		case req := <-c.writeCh:
			if err := c.writeFrame(req.body); err != nil {
				// A failed pipe write means the server is gone. Mark the
				// connection dead BEFORE releasing the sender, so observing
				// the write error implies the death cause is already set and
				// blocked senders on a full queue are released via deadCh.
				// fail is idempotent; the drain branch below takes it from
				// here. The writer holds no locks, so this cannot deadlock.
				c.fail(err)
				req.res <- err
			} else {
				req.res <- nil
			}
		case <-c.deadCh:
			// The connection died: fail everything still queued, then exit.
			// writeCh itself is never closed (send-on-closed panics), so
			// drain it here instead.
			err := c.alive()
			if err == nil {
				err = fmt.Errorf("%s: connection lost", c.name)
			}
			for {
				select {
				case req := <-c.writeCh:
					req.res <- err
				default:
					return
				}
			}
		}
	}
}

// writeFrame performs the actual pipe I/O for one message. It snapshots the
// stdin handle under a read lock and never holds the mutex across the write.
func (c *conn) writeFrame(body []byte) error {
	c.mu.RLock()
	in := c.in
	c.mu.RUnlock()
	if in == nil {
		return fmt.Errorf("%s: stdin closed", c.name)
	}
	_, err := in.Write(frame(body))
	return err
}

// fail marks the connection dead, releasing every pending call and queued
// write. Idempotent: the first cause wins.
func (c *conn) fail(err error) {
	c.mu.Lock()
	if c.dead == nil {
		c.dead = err
	}
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	c.failOnce.Do(func() { close(c.deadCh) })
}

// alive returns the failure cause while the connection is dead, nil
// otherwise.
func (c *conn) alive() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.dead
}

// readLoop consumes framed messages and routes them: responses to their
// waiting caller, server-initiated requests and notifications to the owner's
// hooks.
func (c *conn) readLoop() {
	for {
		msg, err := readFrame(c.out)
		if err != nil {
			// EOF and I/O errors mean the stream is done; framing errors mean
			// it is out of step. Either way the connection is dead.
			c.fail(err)
			return
		}
		switch {
		case msg.isResponse():
			id, ok := msg.responseID()
			if !ok {
				continue
			}
			c.mu.Lock()
			ch, pending := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if pending {
				ch <- msg
				close(ch)
			}
		case len(msg.ID) > 0: // server -> client request; must be answered
			c.onRequest(msg.ID, msg.Method, msg.Params)
		default:
			c.onNotify(msg.Method, msg.Params)
		}
	}
}

// enqueue hands one framed message to the dedicated writer and returns the
// channel the writer will deliver the flush result on. It blocks only on
// enqueueing (backpressure when the queue is full), never on pipe I/O.
// Callers choose whether to wait for the flush.
func (c *conn) enqueue(body []byte) (<-chan error, error) {
	c.mu.RLock()
	dead := c.dead
	ch := c.writeCh
	done := c.deadCh
	c.mu.RUnlock()
	if dead != nil {
		return nil, dead
	}
	req := writeReq{body: body, res: make(chan error, 1)}
	select {
	case ch <- req:
		return req.res, nil
	case <-done:
		return nil, c.connLost()
	}
}

// write enqueues one framed message and waits for it to hit the pipe. If the
// connection dies mid-enqueue, the sender is released via deadCh instead of
// hanging on a queue nobody drains.
func (c *conn) write(body []byte) error {
	res, err := c.enqueue(body)
	if err != nil {
		return err
	}
	select {
	case err := <-res:
		return err
	case <-c.deadCh:
		return c.connLost()
	}
}

// notify marshals and sends a notification, waiting for the flush.
func (c *conn) notify(method string, params any) error {
	body, err := marshalMessage(method, 0, params)
	if err != nil {
		return err
	}
	return c.write(body)
}

// notifyAsync enqueues a notification without waiting for the flush. For
// shutdown-time and cancel-time messages where a hung server must not trap
// the caller.
func (c *conn) notifyAsync(method string, params any) {
	body, err := marshalMessage(method, 0, params)
	if err != nil {
		return
	}
	_, _ = c.enqueue(body)
}

// sendReply marshals and enqueues a response. Fire-and-forget: replies run on
// the readLoop, and a synchronous write there could deadlock against a server
// that is blocked writing to us while its stdin pipe is full. Best-effort is
// fine — the server times out a lost reply.
func (c *conn) sendReply(id json.RawMessage, rpcErr *rpcError, result any) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		msg["error"] = rpcErr
	} else {
		msg["result"] = result
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return
	}
	_, _ = c.enqueue(body)
}

// call sends one JSON-RPC request and decodes the result into out (out may be
// nil to discard it). Cancellation sends $/cancelRequest and frees the
// pending slot; a late response is then ignored instead of delivered nowhere.
func (c *conn) call(ctx context.Context, method string, params, out any) error {
	c.mu.Lock()
	if c.dead != nil {
		err := c.dead
		c.mu.Unlock()
		return err
	}
	c.nextID++
	id := c.nextID
	ch := make(chan rpcMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	// forget drops the pending slot. It runs on every path where the request
	// never reached (or will never reach) the server, so a marshal or write
	// failure cannot leak the entry — and its channel — forever.
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}

	body, err := marshalMessage(method, id, params)
	if err != nil {
		forget()
		return err
	}
	// Enqueue without waiting for the flush: the flush wait below joins the
	// same select as ctx.Done(), so a server that stops reading its stdin
	// cannot trap the caller past its deadline even when the pipe is full.
	flushed, err := c.enqueue(body)
	if err != nil {
		forget()
		return err
	}
	select {
	case err := <-flushed:
		if err != nil {
			forget()
			return err
		}
	case <-ctx.Done():
		forget()
		c.notifyAsync("$/cancelRequest", map[string]any{"id": id})
		return ctx.Err()
	}

	select {
	case <-ctx.Done():
		forget()
		// Tell the server to stop working on something nobody is waiting
		// for. Async: the server may already be wedged, and a synchronous
		// notify here would block with no timeout.
		c.notifyAsync("$/cancelRequest", map[string]any{"id": id})
		return ctx.Err()
	case msg, ok := <-ch:
		if !ok {
			return fmt.Errorf("%s: connection lost", c.name)
		}
		if msg.Error != nil {
			return msg.Error
		}
		if out == nil || len(msg.Result) == 0 || string(msg.Result) == "null" {
			return nil
		}
		if err := json.Unmarshal(msg.Result, out); err != nil {
			return fmt.Errorf("decode %s result: %w", method, err)
		}
		return nil
	}
}

// connLost returns the death cause, or a generic one if fail has not run yet.
func (c *conn) connLost() error {
	if err := c.alive(); err != nil {
		return err
	}
	return fmt.Errorf("%s: connection lost", c.name)
}

// close shuts the session down cleanly: shutdown request, exit notification,
// stdin close, then a kill once the grace period lapses. Idempotent —
// Manager.Close and a failed start can both trigger it, concurrently.
func (c *conn) close() {
	c.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		// The shutdown request respects ctx (see call): a hung server cannot
		// trap us past the deadline.
		_ = c.call(ctx, "shutdown", nil, nil)
		// Deliver the exit notification if the server is healthy enough to
		// take it, but don't wait forever; wedged servers die on stdin EOF or
		// the kill timer below.
		if body, err := marshalMessage("exit", 0, nil); err == nil {
			if flushed, err := c.enqueue(body); err == nil {
				select {
				case <-flushed:
				case <-time.After(exitFlushWait):
				}
			}
		}
		c.mu.Lock()
		in := c.in
		c.mu.Unlock()
		if in != nil {
			_ = in.Close()
		}
		c.mu.RLock()
		cmd := c.cmd
		c.mu.RUnlock()
		if cmd != nil && cmd.Process != nil {
			time.AfterFunc(killGrace, func() { _ = cmd.Process.Kill() })
		}
	})
}

// stderrLog forwards server stderr lines to the debug log. Language servers
// log to stderr, and losing that output makes a misbehaving server
// undebuggable; the log file keeps the TUI clean.
type stderrLog struct {
	name string
	buf  []byte
}

func (w *stderrLog) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			// Bound the partial-line buffer: a server that never terminates
			// its output must not grow it forever.
			if len(w.buf) > 4<<10 {
				debuglog.Logf("lsp %s stderr: %s\n", w.name, w.buf)
				w.buf = w.buf[:0]
			}
			break
		}
		debuglog.Logf("lsp %s stderr: %s\n", w.name, w.buf[:idx])
		w.buf = w.buf[idx+1:]
	}
	return len(p), nil
}

// marshalMessage builds a JSON-RPC 2.0 message body. An id of 0 means
// notification (no id field).
func marshalMessage(method string, id int64, params any) ([]byte, error) {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != 0 {
		msg["id"] = id
	}
	if params != nil {
		msg["params"] = params
	}
	return json.Marshal(msg)
}
