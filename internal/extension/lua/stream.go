package lua

import (
	"context"
	"errors"
	"fmt"
	"iter"

	"github.com/pulseaiclub/lug"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
)

var errStreamStopped = errors.New("extension model stream stopped")

// StreamModel invokes a served model synchronously. One environment runs one
// stream at a time; separate extensions stream in parallel.
func (r *Runtime) StreamModel(ctx context.Context, req ext.ModelInvoke) iter.Seq2[ext.ModelStreamEvent, error] {
	return func(yield func(ext.ModelStreamEvent, error) bool) {
		if r.Closed() {
			yield(ext.ModelStreamEvent{}, errClosed)
			return
		}
		r.modelsMu.RLock()
		entry, ok := r.models[req.Model]
		r.modelsMu.RUnlock()
		if !ok || entry.stream.Closure() == nil {
			yield(ext.ModelStreamEvent{}, fmt.Errorf("model %q has no stream handler", req.Model))
			return
		}
		streamCtx, cancel := context.WithCancel(ctx)
		stopRuntime := context.AfterFunc(r.ctx, cancel)
		defer func() {
			stopRuntime()
			cancel()
		}()
		run := &streamRun{ctx: streamCtx, cancel: cancel, yield: yield}
		emit := lug.ValueOf(run.emit)
		err := r.withCall(streamCtx, func() error {
			_, err := lug.CallErr(r.env, entry.stream, lug.TableVal(modelRequest(req)), emit)
			return err
		})
		if run.stopped {
			return
		}
		if err != nil {
			yield(ext.ModelStreamEvent{}, r.stopError(streamCtx, err))
			return
		}
		if err := streamCtx.Err(); err != nil {
			yield(ext.ModelStreamEvent{}, r.stopError(streamCtx, err))
			return
		}
		yield(ext.ModelStreamEvent{Type: "done"}, nil)
	}
}

// stopError prefers the runtime-closed error over the cancellation it causes.
func (r *Runtime) stopError(ctx context.Context, fallback error) error {
	if r.Closed() {
		return errClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fallback
}

type streamRun struct {
	ctx     context.Context
	cancel  context.CancelFunc
	yield   func(ext.ModelStreamEvent, error) bool
	stopped bool
}

func (s *streamRun) emit(delta *lug.Table) error {
	if s.stopped {
		return errStreamStopped
	}
	if err := s.ctx.Err(); err != nil {
		return err
	}
	event, err := modelEvent(delta)
	if err != nil {
		return err
	}
	if !s.yield(event, nil) {
		s.stopped = true
		s.cancel()
		return errStreamStopped
	}
	return nil
}

func modelRequest(req ext.ModelInvoke) *lug.Table {
	table := lug.NewTable()
	table.Set(lug.String("model"), lug.String(req.Model))
	table.Set(lug.String("system_prompt"), lug.String(req.SystemPrompt))
	table.Set(lug.String("think"), lug.String(req.Think))
	table.Set(lug.String("messages"), jsonTable(req.MessagesJSON))
	table.Set(lug.String("tools"), jsonTable(req.ToolsJSON))
	return table
}

// jsonTable decodes host JSON into a Lua table, so scripts can index messages
// and tools without a nil check.
func jsonTable(source []byte) lug.Value {
	decoded, err := decodeJSON(source)
	if err != nil || decoded == nil {
		return lug.TableVal(lug.NewTable())
	}
	return toLua(decoded)
}

func modelEvent(delta *lug.Table) (ext.ModelStreamEvent, error) {
	if delta == nil {
		return ext.ModelStreamEvent{}, errors.New("emit expects a delta table")
	}
	event := ext.ModelStreamEvent{
		Type:      "delta",
		Content:   textField(delta, "content"),
		Reasoning: textField(delta, "reasoning"),
	}
	var err error
	if event.ToolCalls, err = jsonField(delta, "tool_calls"); err != nil {
		return ext.ModelStreamEvent{}, err
	}
	if event.UsageJSON, err = jsonField(delta, "usage"); err != nil {
		return ext.ModelStreamEvent{}, err
	}
	return event, nil
}
