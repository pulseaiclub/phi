package kinds

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/plugin/lua"
)

// streamAccumulator validates emitted events and keeps the authoritative copy
// of the reply the final done event reports.
type streamAccumulator struct {
	content   strings.Builder
	reasoning strings.Builder
	usage     core.Usage
	toolCalls []core.ToolCall
}

func (a *streamAccumulator) event(value lug.Value) (core.StreamEvent, error) {
	table := value.Table()
	if table == nil {
		return core.StreamEvent{}, errors.New("emit expects a table")
	}
	key, item, ok := table.Next(lug.Nil)
	if !ok {
		return core.StreamEvent{}, errors.New("emit expects exactly one field per call")
	}
	// Validate the envelope before touching the reply: Lua can catch emit errors.
	if _, _, more := table.Next(key); more {
		return core.StreamEvent{}, errors.New("emit expects exactly one field per call")
	}
	name, isString := lug.AsString(key)
	if !isString {
		return core.StreamEvent{}, errors.New("emit field names must be strings")
	}
	var event core.StreamEvent
	switch name {
	case "content":
		text, ok := lug.AsString(item)
		if !ok || text == "" {
			return core.StreamEvent{}, errors.New("emit content must be a non-empty string")
		}
		a.content.WriteString(text)
		event.Delta.Content = text
	case "reasoning":
		text, ok := lug.AsString(item)
		if !ok || text == "" {
			return core.StreamEvent{}, errors.New("emit reasoning must be a non-empty string")
		}
		a.reasoning.WriteString(text)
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
		Content:          a.content.String(),
		ReasoningContent: a.reasoning.String(),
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
	var usage core.Usage
	var prompt, completion, total bool
	for key, item, ok := table.Next(lug.Nil); ok; key, item, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString {
			return core.Usage{}, errors.New("emit usage field names must be strings")
		}
		number, ok := lug.AsInt(item)
		// The exclusive bound avoids float64 rounding MaxInt up during conversion.
		const intLimit = math.MaxInt + 1
		if item.Type() != "number" || !ok || number < 0 || item.Num() >= intLimit {
			return core.Usage{}, fmt.Errorf("emit usage %s must be a non-negative integer", name)
		}
		switch name {
		case "prompt_tokens":
			usage.PromptTokens, prompt = int(number), true
		case "completion_tokens":
			usage.CompletionTokens, completion = int(number), true
		case "total_tokens":
			usage.TotalTokens, total = int(number), true
		default:
			return core.Usage{}, errors.New("emit usage accepts only prompt_tokens, completion_tokens, total_tokens")
		}
	}
	if !prompt {
		return core.Usage{}, errors.New("emit usage requires prompt_tokens")
	}
	if !completion {
		return core.Usage{}, errors.New("emit usage requires completion_tokens")
	}
	if !total {
		return core.Usage{}, errors.New("emit usage requires total_tokens")
	}
	return usage, nil
}

func parseChatToolCalls(value lug.Value) ([]core.ToolCall, error) {
	items, err := lua.DenseArray(value)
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
