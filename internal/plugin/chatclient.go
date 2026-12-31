package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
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
	return llm.CompactResult{Text: strings.TrimSpace(acc.content)}, nil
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
	_, err := runtime.locked(ctx, func() ([]lug.Value, error) {
		// Bound inside the same lock that serializes the call, so concurrent
		// streams cannot swap the emit callback under each other.
		emit := bindTemp(runtime.Env, "__plugin_chat_emit", func(args ...lug.Value) (lug.Value, error) {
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
		_, err := lug.CallErr(runtime.Env, c.model.stream, request, emit)
		return nil, err
	})
	if err != nil {
		return fmt.Errorf("plugin %q stream: %w", runtime.Metadata.ID, err)
	}
	return nil
}

// streamAccumulator validates emitted events and keeps the authoritative copy
// of the reply the final done event reports.
type streamAccumulator struct {
	content   string
	reasoning string
	usage     core.Usage
	toolCalls []core.ToolCall
}

func (a *streamAccumulator) event(value lug.Value) (core.StreamEvent, error) {
	table := value.Table()
	if table == nil {
		return core.StreamEvent{}, errors.New("emit expects a table")
	}
	var (
		event  core.StreamEvent
		fields int
	)
	for key, item, ok := table.Next(lug.Nil); ok; key, item, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString {
			return core.StreamEvent{}, errors.New("emit field names must be strings")
		}
		switch name {
		case "content":
			text, ok := lug.AsString(item)
			if !ok || text == "" {
				return core.StreamEvent{}, errors.New("emit content must be a non-empty string")
			}
			a.content += text
			event.Delta.Content = text
		case "reasoning":
			text, ok := lug.AsString(item)
			if !ok || text == "" {
				return core.StreamEvent{}, errors.New("emit reasoning must be a non-empty string")
			}
			a.reasoning += text
			event.Delta.ReasoningContent = text
		case "usage":
			usage, err := parseUsage(item)
			if err != nil {
				return core.StreamEvent{}, err
			}
			a.usage = usage
		case "tool_calls":
			calls, err := parseChatToolCalls(item)
			if err != nil {
				return core.StreamEvent{}, err
			}
			a.toolCalls = append(a.toolCalls, calls...)
		default:
			return core.StreamEvent{}, fmt.Errorf("emit has unknown field %q", name)
		}
		fields++
	}
	if fields != 1 {
		return core.StreamEvent{}, errors.New("emit expects exactly one field per call")
	}
	if event.Delta.Content != "" || event.Delta.ReasoningContent != "" {
		event.Type = core.StreamEventTypeDelta
		return event, nil
	}
	// usage and tool_calls emissions are bookkeeping; they surface on the
	// final done event, not as deltas.
	return core.StreamEvent{}, nil
}

func (a *streamAccumulator) finalEvent() core.StreamEvent {
	final := &core.Message{
		Role:             core.RoleAssistant,
		Content:          a.content,
		ReasoningContent: a.reasoning,
		ToolCalls:        a.toolCalls,
		Usage:            a.usage,
	}
	return core.StreamEvent{Type: core.StreamEventTypeDone, Usage: a.usage, Final: final}
}

func parseUsage(value lug.Value) (core.Usage, error) {
	table := value.Table()
	if table == nil {
		return core.Usage{}, errors.New("emit usage must be a table")
	}
	fields := map[string]int64{}
	for key, item, ok := table.Next(lug.Nil); ok; key, item, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString {
			return core.Usage{}, errors.New("emit usage field names must be strings")
		}
		number, ok := lug.AsInt(item)
		if item.Type() != "number" || !ok || number < 0 {
			return core.Usage{}, fmt.Errorf("emit usage %s must be a non-negative integer", name)
		}
		fields[name] = number
	}
	prompt, ok := fields["prompt_tokens"]
	if !ok {
		return core.Usage{}, errors.New("emit usage requires prompt_tokens")
	}
	completion, ok := fields["completion_tokens"]
	if !ok {
		return core.Usage{}, errors.New("emit usage requires completion_tokens")
	}
	total, ok := fields["total_tokens"]
	if !ok {
		return core.Usage{}, errors.New("emit usage requires total_tokens")
	}
	if len(fields) != 3 {
		return core.Usage{}, errors.New("emit usage accepts only prompt_tokens, completion_tokens, total_tokens")
	}
	return core.Usage{
		PromptTokens:     int(prompt),
		CompletionTokens: int(completion),
		TotalTokens:      int(total),
	}, nil
}

func parseChatToolCalls(value lug.Value) ([]core.ToolCall, error) {
	items, err := denseArray(value)
	if err != nil {
		return nil, fmt.Errorf("emit tool_calls must be an array: %w", err)
	}
	calls := make([]core.ToolCall, 0, len(items))
	for i, item := range items {
		call, err := parseChatToolCall(item)
		if err != nil {
			return nil, fmt.Errorf("tool_calls[%d]: %w", i+1, err)
		}
		calls = append(calls, call)
	}
	return calls, nil
}

func parseChatToolCall(value lug.Value) (core.ToolCall, error) {
	table := value.Table()
	if table == nil {
		return core.ToolCall{}, errors.New("expected a table")
	}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString {
			return core.ToolCall{}, errors.New("field names must be strings")
		}
		switch name {
		case "id", "name", "arguments":
		default:
			return core.ToolCall{}, fmt.Errorf("unknown field %q", name)
		}
	}
	id, _ := lug.AsString(table.Get(lug.String("id")))
	name, _ := lug.AsString(table.Get(lug.String("name")))
	arguments, _ := lug.AsString(table.Get(lug.String("arguments")))
	if id == "" || name == "" {
		return core.ToolCall{}, errors.New("id and name must be non-empty strings")
	}
	if !json.Valid([]byte(arguments)) {
		return core.ToolCall{}, errors.New("arguments must be a valid JSON document")
	}
	return core.ToolCall{
		ID:       id,
		Type:     "function",
		Function: core.Function{Name: name, Arguments: arguments},
	}, nil
}

// buildChatRequest shapes the host-side turn for the Lua stream function:
// system_prompt, messages, and the tool schemas the model may call.
func buildChatRequest(system string, messages []core.Message, defs []core.ToolDefinition) (lug.Value, error) {
	request := lug.NewTableCap(0, 3)
	request.Set(lug.String("system_prompt"), lug.String(system))
	items := lug.NewTableCap(len(messages), 0)
	for i, message := range messages {
		items.Set(lug.Int(int64(i+1)), lug.TableVal(chatMessageTable(message)))
	}
	request.Set(lug.String("messages"), lug.TableVal(items))
	tools, err := chatToolsTable(defs)
	if err != nil {
		return lug.Nil, err
	}
	request.Set(lug.String("tools"), tools)
	return lug.TableVal(request), nil
}

func chatMessageTable(message core.Message) *lug.Table {
	table := lug.NewTableCap(0, 6)
	table.Set(lug.String("role"), lug.String(string(message.Role)))
	table.Set(lug.String("content"), lug.String(message.Content))
	if message.ToolCallID != "" {
		table.Set(lug.String("tool_call_id"), lug.String(message.ToolCallID))
	}
	if len(message.ToolCalls) > 0 {
		calls := lug.NewTableCap(len(message.ToolCalls), 0)
		for i, call := range message.ToolCalls {
			entry := lug.NewTableCap(0, 3)
			entry.Set(lug.String("id"), lug.String(call.ID))
			entry.Set(lug.String("name"), lug.String(call.Function.Name))
			entry.Set(lug.String("arguments"), lug.String(call.Function.Arguments))
			calls.Set(lug.Int(int64(i+1)), lug.TableVal(entry))
		}
		table.Set(lug.String("tool_calls"), lug.TableVal(calls))
	}
	if len(message.Images) > 0 {
		images := lug.NewTableCap(len(message.Images), 0)
		for i, image := range message.Images {
			entry := lug.NewTableCap(0, 2)
			entry.Set(lug.String("data"), lug.String(image.Data))
			entry.Set(lug.String("mime_type"), lug.String(image.MimeType))
			images.Set(lug.Int(int64(i+1)), lug.TableVal(entry))
		}
		table.Set(lug.String("images"), lug.TableVal(images))
	}
	return table
}

func chatToolsTable(defs []core.ToolDefinition) (lug.Value, error) {
	tools := lug.NewTableCap(len(defs), 0)
	for i, def := range defs {
		table := lug.NewTableCap(0, 3)
		table.Set(lug.String("name"), lug.String(def.Name))
		table.Set(lug.String("description"), lug.String(def.Description))
		parameters, err := luaJSON(schemaValue(def.Params))
		if err != nil {
			return lug.Nil, fmt.Errorf("tools[%d] %q: %w", i+1, def.Name, err)
		}
		table.Set(lug.String("parameters"), parameters)
		tools.Set(lug.Int(int64(i+1)), lug.TableVal(table))
	}
	return lug.TableVal(tools), nil
}

// schemaValue flattens tool parameters into a decoded-JSON tree.
func schemaValue(params *core.FunctionParameters) any {
	if params == nil {
		return nil
	}
	value := map[string]any{"type": params.Type, "properties": params.Properties}
	if len(params.Required) > 0 {
		required := make([]any, len(params.Required))
		for i, name := range params.Required {
			required[i] = name
		}
		value["required"] = required
	}
	return value
}

// luaJSON converts a decoded-JSON value tree into lug values.
func luaJSON(value any) (lug.Value, error) {
	switch value := value.(type) {
	case nil:
		return lug.Nil, nil
	case string:
		return lug.String(value), nil
	case bool:
		return lug.Bool(value), nil
	case int:
		return lug.Int(int64(value)), nil
	case int64:
		return lug.Int(value), nil
	case float64:
		return lug.Number(value), nil
	case []any:
		items := lug.NewTableCap(len(value), 0)
		for i, item := range value {
			converted, err := luaJSON(item)
			if err != nil {
				return lug.Nil, err
			}
			items.Set(lug.Int(int64(i+1)), converted)
		}
		return lug.TableVal(items), nil
	case []string:
		items := lug.NewTableCap(len(value), 0)
		for i, item := range value {
			items.Set(lug.Int(int64(i+1)), lug.String(item))
		}
		return lug.TableVal(items), nil
	case map[string]any:
		table := lug.NewTableCap(0, len(value))
		for key, item := range value {
			converted, err := luaJSON(item)
			if err != nil {
				return lug.Nil, err
			}
			table.Set(lug.String(key), converted)
		}
		return lug.TableVal(table), nil
	default:
		return lug.Nil, fmt.Errorf("unsupported value type %T", value)
	}
}
