package phi

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/pulseaiclub/phi/ext/go/pxb"
)

const (
	maxDeferredFrames = 32
	maxDeferredBytes  = pxb.MaxPayload
	oversizeResponse  = "extension response exceeds PXB maximum payload (16 MiB)"
)

// hostCallStopped unwinds the synchronous handler to Run when a nested host
// call (confirm, select, input) cannot complete: shutdown or a fatal connection
// error. Returning a negative answer would let the handler continue.
type hostCallStopped struct{}

func (extension *ExtensionAPI) stopped() bool {
	extension.mu.Lock()
	defer extension.mu.Unlock()
	return extension.shutdown || extension.writeErr != nil
}

func (extension *ExtensionAPI) fail(err error) {
	extension.mu.Lock()
	defer extension.mu.Unlock()
	if extension.writeErr == nil {
		extension.writeErr = err
	}
}

// interruptibleReader serves r through an in-memory pipe so a blocked read can
// be woken: on ctx cancellation the pipe writer is closed with the cancellation
// error, making a pending pxb.Read return immediately even when the underlying
// reader is an inherited stdin pipe the host keeps open. The pump may stay
// blocked on the underlying reader if the host never closes or writes — the
// process is exiting at that point anyway.
func interruptibleReader(ctx context.Context, r io.Reader) (io.Reader, func()) {
	pr, pw := io.Pipe()
	stop := make(chan struct{})
	var stopOnce sync.Once
	go func() {
		defer pw.Close()
		buf := make([]byte, 64*1024)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				if _, werr := pw.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					_ = pw.CloseWithError(err)
				}
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	return pr, func() {
		stopOnce.Do(func() {
			close(stop)
			err := ctx.Err()
			if err == nil {
				err = context.Canceled
			}
			_ = pw.CloseWithError(err)
		})
	}
}

func (extension *ExtensionAPI) nextFrame() (pxb.Frame, error) {
	if len(extension.deferred) == 0 {
		return extension.rd.Read()
	}
	fr := extension.deferred[0]
	extension.deferred[0] = pxb.Frame{}
	extension.deferred = extension.deferred[1:]
	extension.deferredBytes -= len(fr.Body)
	return fr, nil
}

func (extension *ExtensionAPI) write(typ, flags uint16, id uint32, body []byte) {
	extension.mu.Lock()
	defer extension.mu.Unlock()
	if extension.shutdown || extension.writeErr != nil {
		return
	}
	// Replace oversized RPC responses before touching the transport: the host
	// must receive the original ID instead of waiting for a timeout.
	if len(body) > pxb.MaxPayload {
		switch typ {
		case pxb.TypeToolResult:
			body = pxb.EncodeToolResult(
				pxb.ToolResultMsg{IsError: true, Error: oversizeResponse, Content: oversizeResponse},
			)
		case pxb.TypeCommandResponse:
			body = pxb.EncodeCommandResponse(pxb.CommandResponse{Error: oversizeResponse})
		case pxb.TypeToolDetailResult:
			// Detail responses have no error field on the current wire.
			body = pxb.EncodeToolDetailResult(pxb.ToolDetailResult{Detail: oversizeResponse})
		case pxb.TypeInterceptResponse:
			body = pxb.EncodeInterceptResp(
				pxb.InterceptResp{Block: true, Cancel: true, Stop: true, Reason: oversizeResponse},
			)
		}
	}
	extension.writeErr = extension.wr.Write(typ, flags, id, body)
}
