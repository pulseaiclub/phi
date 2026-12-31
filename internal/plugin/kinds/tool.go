package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
	"github.com/pulseaiclub/phi/internal/plugin/schema"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// parseTool validates one plugin.tool{...} declaration and binds it to runtime.
func parseTool(table *lug.Table, runtime *pluginruntime.PluginRuntime) (tooldef.Tool, error) {
	allowed := map[string]bool{"name": true, "description": true, "input": true, "readable": true, "run": true}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || !allowed[name] {
			return tooldef.Tool{}, fmt.Errorf("tool has unknown field %q", name)
		}
	}
	name, ok := lug.AsString(table.Get(lug.String("name")))
	if !ok || name == "" || !toolNamePattern.MatchString(name) {
		return tooldef.Tool{}, errors.New("tool name must match [a-zA-Z0-9_.-]+ and be non-empty")
	}
	description, ok := lug.AsString(table.Get(lug.String("description")))
	if !ok {
		return tooldef.Tool{}, fmt.Errorf("tool %q description must be a string", name)
	}
	compiled, err := schema.Compile(schema.NormalizeInput(table.Get(lug.String("input"))), "tool "+name+" input")
	if err != nil {
		return tooldef.Tool{}, err
	}
	params, err := compiled.Parameters()
	if err != nil {
		return tooldef.Tool{}, fmt.Errorf("tool %q: %w", name, err)
	}
	run := table.Get(lug.String("run"))
	if run.Type() != "function" {
		return tooldef.Tool{}, fmt.Errorf("tool %q run must be a function", name)
	}
	readable := false
	if value := table.Get(lug.String("readable")); !value.IsNil() {
		var readableOK bool
		readable, readableOK = lug.AsBool(value)
		if !readableOK {
			return tooldef.Tool{}, fmt.Errorf("tool %q readable must be boolean", name)
		}
	}
	return tooldef.Tool{
		Definition: core.ToolDefinition{Name: name, Description: description, Params: params, Readable: readable},
		Run: func(ctx context.Context, input json.RawMessage) (result tooldef.Result, err error) {
			luaInput, err := compiled.Decode(input)
			if err != nil {
				return tooldef.Result{}, err
			}
			return invokeTool(ctx, runtime, run, luaInput)
		},
	}, nil
}

// ParseTool adapts the tool parser for callers across the package boundary.
func ParseTool(table *lug.Table, runtime *pluginruntime.PluginRuntime) (tooldef.Tool, error) {
	return parseTool(table, runtime)
}

func invokeTool(
	ctx context.Context,
	runtime *pluginruntime.PluginRuntime,
	fn, input lug.Value,
) (result tooldef.Result, err error) {
	rets, err := pluginruntime.Call(runtime, ctx, fn, input)
	if err != nil {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool: %w", runtime.Metadata.ID, err)
	}
	if len(rets) != 1 {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool must return exactly one value", runtime.Metadata.ID)
	}
	if text, ok := lug.AsString(rets[0]); ok {
		return tooldef.Result{Content: text}, nil
	}
	table := rets[0].Table()
	if table == nil {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool result must be a string or table", runtime.Metadata.ID)
	}
	content, ok := lug.AsString(table.Get(lug.String("content")))
	if !ok {
		return tooldef.Result{}, fmt.Errorf("plugin %q tool result content must be a string", runtime.Metadata.ID)
	}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || name != "content" {
			return tooldef.Result{}, fmt.Errorf("plugin %q tool result has unknown field %q", runtime.Metadata.ID, name)
		}
	}
	return tooldef.Result{Content: content}, nil
}
