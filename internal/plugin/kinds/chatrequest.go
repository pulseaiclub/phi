package kinds

import (
	"fmt"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
)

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
		value["required"] = params.Required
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
