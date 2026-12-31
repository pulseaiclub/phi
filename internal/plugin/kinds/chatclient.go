package kinds

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
	"github.com/pulseaiclub/phi/internal/plugin/lua"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

// chatClient serves one plugin chat model: Stream drives the Lua
// stream(request, emit) function and turns emitted events into core.StreamEvents,
// so plugin-produced streams ride the same pipeline as provider SSE streams.
type chatClient struct {
	model  ChatModel
	defs   []core.ToolDefinition
	system string
}

// Stream implements llm.ChatClient. The Lua function runs on a producer
// goroutine pushing events through an unbounded-consumer channel; the
// iterator always drains until the channel closes so a stopped consumer can
// never block an emit and wedge the runtime's serialized callback lock.
func (c *chatClient) Stream(ctx context.Context, messages []core.Message) iter.Seq2[core.StreamEvent, error] {
	return c.run(ctx, messages, &streamAccumulator{})
}

// Compact implements llm.Compactor by reusing the stream function: the
// summarization prompt goes in as a single user message and the accumulated
// content comes back as the summary.
func (c *chatClient) Compact(ctx context.Context, req llm.CompactRequest) (llm.CompactResult, error) {
	acc := &streamAccumulator{}
	for _, err := range c.run(ctx, []core.Message{{Role: core.RoleUser, Content: req.Prompt}}, acc) {
		if err != nil {
			return llm.CompactResult{}, err
		}
	}
	return llm.CompactResult{Text: strings.TrimSpace(acc.content.String())}, nil
}

func (c *chatClient) run(
	ctx context.Context,
	messages []core.Message,
	acc *streamAccumulator,
) iter.Seq2[core.StreamEvent, error] {
	return func(yield func(core.StreamEvent, error) bool) {
		request, err := buildChatRequest(c.system, messages, c.defs)
		if err != nil {
			yield(core.StreamEvent{}, err)
			return
		}
		events := make(chan core.StreamEvent)
		done := make(chan error, 1)
		go func() {
			defer close(events)
			done <- c.invoke(ctx, request, acc, events)
		}()
		stopped := false
		for event := range events {
			if stopped {
				continue
			}
			if !yield(event, nil) {
				stopped = true
			}
		}
		if err := <-done; err != nil {
			if !stopped {
				yield(core.StreamEvent{}, err)
			}
			return
		}
		if !stopped {
			yield(acc.finalEvent(), nil)
		}
	}
}

func (c *chatClient) invoke(
	ctx context.Context,
	request lug.Value,
	acc *streamAccumulator,
	events chan<- core.StreamEvent,
) error {
	runtime := c.model.runtime
	_, err := pluginruntime.Locked(runtime, ctx, func(env *lug.Env) ([]lug.Value, error) {
		// Bound inside the same lock that serializes the call, so concurrent
		// streams cannot swap the emit callback under each other.
		emit := lua.BindTemp(env, "__plugin_chat_emit", func(args ...lug.Value) (lug.Value, error) {
			if len(args) != 1 {
				return lug.Nil, errors.New("emit expects one table")
			}
			event, err := acc.event(args[0])
			if err != nil {
				return lug.Nil, err
			}
			if event.Type != "" {
				events <- event
			}
			return lug.Nil, nil
		})
		_, err := lug.CallErr(env, c.model.stream, request, emit)
		return nil, err
	})
	if err != nil {
		return fmt.Errorf("plugin %q stream: %w", runtime.Metadata.ID, err)
	}
	return nil
}
