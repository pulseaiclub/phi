package kinds

import (
	"fmt"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
)

// buildChatRequest shapes the host-side turn for the Lua stream function:
// system_prompt, messages, and the tool schemas the model may call.
func buildChatRequest(system string, messages []core.Message, tools chatToolsTemplate) (lug.Value, error) {
	if tools.err != nil {
		return lug.Nil, tools.err
	}
	request := lug.NewTableCap(0, 3)
	request.Set(lug.String("system_prompt"), lug.String(system))
	items := lug.NewTableCap(len(messages), 0)
	for i, message := range messages {
		items.Set(lug.Int(int64(i+1)), lug.TableVal(chatMessageTable(message)))
	}
	request.Set(lug.String("messages"), lug.TableVal(items))
	request.Set(lug.String("tools"), tools.table.materialize())
	return lug.TableVal(request), nil
}

func chatMessageTable(message core.Message) *lug.Table {
	fields := 2
	if message.ToolCallID != "" {
		fields++
	}
	if len(message.ToolCalls) > 0 {
		fields++
	}
	if len(message.Images) > 0 {
		fields++
	}
	table := lug.NewTableCap(0, fields)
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

// chatToolsTemplate owns the schema snapshot for one client. A conversion
// error is saved for the request, rather than reported during construction.
type chatToolsTemplate struct {
	table chatTableTemplate
	err   error
}

// Templates keep preconverted keys and scalars, but no mutable Lua tables.
// Materializing each table in one pass avoids looking up its shape on every turn.
type chatTableTemplate struct {
	arrayCap int
	entries  []chatTableEntry
}

type chatTableEntry struct {
	key lug.Value
	chatValueTemplate
}

type chatValueTemplate struct {
	scalar lug.Value
	table  *chatTableTemplate
}

func (t chatTableTemplate) materialize() lug.Value {
	table := lug.NewTableCap(t.arrayCap, len(t.entries)-t.arrayCap)
	for _, entry := range t.entries {
		value := entry.scalar
		if entry.table != nil {
			value = entry.table.materialize()
		}
		table.Set(entry.key, value)
	}
	return lug.TableVal(table)
}

func prepareChatTools(defs []core.ToolDefinition) chatToolsTemplate {
	tools := chatTableTemplate{arrayCap: len(defs), entries: make([]chatTableEntry, len(defs))}
	for i, def := range defs {
		parameters, err := prepareChatValue(schemaValue(def.Params))
		if err != nil {
			return chatToolsTemplate{err: fmt.Errorf("tools[%d] %q: %w", i+1, def.Name, err)}
		}
		tool := &chatTableTemplate{entries: []chatTableEntry{
			{lug.String("name"), chatValueTemplate{scalar: lug.String(def.Name)}},
			{lug.String("description"), chatValueTemplate{scalar: lug.String(def.Description)}},
			{lug.String("parameters"), parameters},
		}}
		tools.entries[i] = chatTableEntry{lug.Int(int64(i + 1)), chatValueTemplate{table: tool}}
	}
	return chatToolsTemplate{table: tools}
}

// schemaValue flattens tool parameters into a decoded-JSON tree.
func schemaValue(params *core.FunctionParameters) any {
	if params == nil {
		return nil
	}
	value := map[string]any{"type": params.Type, "properties": params.Properties}
	if len(params.Required) > 0 {
		value["required"] = params.Required
	}
	return value
}

func prepareChatValue(value any) (chatValueTemplate, error) {
	switch value := value.(type) {
	case nil:
		return chatValueTemplate{}, nil
	case string:
		return chatValueTemplate{scalar: lug.String(value)}, nil
	case bool:
		return chatValueTemplate{scalar: lug.Bool(value)}, nil
	case int:
		return chatValueTemplate{scalar: lug.Int(int64(value))}, nil
	case int64:
		return chatValueTemplate{scalar: lug.Int(value)}, nil
	case float64:
		return chatValueTemplate{scalar: lug.Number(value)}, nil
	case []any:
		table := &chatTableTemplate{arrayCap: len(value), entries: make([]chatTableEntry, len(value))}
		for i, item := range value {
			converted, err := prepareChatValue(item)
			if err != nil {
				return chatValueTemplate{}, err
			}
			table.entries[i] = chatTableEntry{lug.Int(int64(i + 1)), converted}
		}
		return chatValueTemplate{table: table}, nil
	case []string:
		table := &chatTableTemplate{arrayCap: len(value), entries: make([]chatTableEntry, len(value))}
		for i, item := range value {
			table.entries[i] = chatTableEntry{lug.Int(int64(i + 1)), chatValueTemplate{scalar: lug.String(item)}}
		}
		return chatValueTemplate{table: table}, nil
	case map[string]any:
		table := &chatTableTemplate{entries: make([]chatTableEntry, 0, len(value))}
		for key, item := range value {
			converted, err := prepareChatValue(item)
			if err != nil {
				return chatValueTemplate{}, err
			}
			table.entries = append(table.entries, chatTableEntry{lug.String(key), converted})
		}
		return chatValueTemplate{table: table}, nil
	default:
		return chatValueTemplate{}, fmt.Errorf("unsupported value type %T", value)
	}
}
