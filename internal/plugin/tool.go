package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

const schemaMarker = "__phi_plugin_schema"

var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type luaSchema struct {
	kind        string
	description string
	optional    bool
	enum        []any
	item        *luaSchema
	fields      map[string]*luaSchema
}

type pendingTool struct {
	definition core.ToolDefinition
	schema     *luaSchema
	run        lug.Value
}

func schemaTable(kind string) *lug.Table {
	t := lug.NewTableCap(0, 1)
	t.Set(lug.String(schemaMarker), lug.String(kind))
	return t
}

func schemaFunction(env *lug.Env, name string, fn func([]lug.Value) (lug.Value, error)) lug.Value {
	lug.Bind(env, name, func(args ...lug.Value) (lug.Value, error) { return fn(args) })
	value := env.Get(name)
	env.Set(name, lug.Nil)
	return value
}

func makeSchemaAPI(env *lug.Env) *lug.Table {
	schema := lug.NewTableCap(0, 7)
	schema.Set(
		lug.String("string"),
		schemaFunction(env, "__phi_schema_string", func(args []lug.Value) (lug.Value, error) {
			return scalarSchema(args, "string")
		}),
	)
	schema.Set(
		lug.String("integer"),
		schemaFunction(env, "__phi_schema_integer", func(args []lug.Value) (lug.Value, error) {
			return scalarSchema(args, "integer")
		}),
	)
	schema.Set(
		lug.String("number"),
		schemaFunction(env, "__phi_schema_number", func(args []lug.Value) (lug.Value, error) {
			return scalarSchema(args, "number")
		}),
	)
	schema.Set(
		lug.String("boolean"),
		schemaFunction(env, "__phi_schema_boolean", func(args []lug.Value) (lug.Value, error) {
			return scalarSchema(args, "boolean")
		}),
	)
	schema.Set(lug.String("enum"), schemaFunction(env, "__phi_schema_enum", func(args []lug.Value) (lug.Value, error) {
		if len(args) < 1 || len(args) > 3 {
			return lug.Nil, errors.New("schema.enum expects values, optional description, and options")
		}
		values := args[0].Table()
		if values == nil || values.Len() == 0 {
			return lug.Nil, errors.New("schema.enum values must be a non-empty array")
		}
		t := schemaTable("enum")
		copy := lug.NewTableCap(values.Len(), 0)
		for i := 1; i <= values.Len(); i++ {
			v := values.Get(lug.Int(int64(i)))
			if v.Type() != "string" && v.Type() != "number" && v.Type() != "boolean" {
				return lug.Nil, errors.New("schema.enum values must be strings, numbers, or booleans")
			}
			copy.Set(lug.Int(int64(i)), v)
		}
		t.Set(lug.String("values"), lug.TableVal(copy))
		if err := applySchemaOptions("enum", t, argOrNil(args, 1), argOrNil(args, 2)); err != nil {
			return lug.Nil, err
		}
		return lug.TableVal(t), nil
	}))
	schema.Set(
		lug.String("array"),
		schemaFunction(env, "__phi_schema_array", func(args []lug.Value) (lug.Value, error) {
			if len(args) < 1 || len(args) > 3 {
				return lug.Nil, errors.New("schema.array expects item, optional description, and options")
			}
			if args[0].Table() == nil || args[0].Table().Get(lug.String(schemaMarker)).IsNil() {
				return lug.Nil, errors.New("schema.array item must be a schema")
			}
			t := schemaTable("array")
			t.Set(lug.String("item"), args[0])
			if err := applySchemaOptions("array", t, argOrNil(args, 1), argOrNil(args, 2)); err != nil {
				return lug.Nil, err
			}
			return lug.TableVal(t), nil
		}),
	)
	schema.Set(
		lug.String("object"),
		schemaFunction(env, "__phi_schema_object", func(args []lug.Value) (lug.Value, error) {
			if len(args) < 1 || len(args) > 3 {
				return lug.Nil, errors.New("schema.object expects fields, optional description, and options")
			}
			fields := args[0].Table()
			if fields == nil {
				return lug.Nil, errors.New("schema.object fields must be a table")
			}
			t := schemaTable("object")
			t.Set(lug.String("fields"), args[0])
			if err := applySchemaOptions("object", t, argOrNil(args, 1), argOrNil(args, 2)); err != nil {
				return lug.Nil, err
			}
			return lug.TableVal(t), nil
		}),
	)
	return schema
}

func argOrNil(args []lug.Value, i int) lug.Value {
	if i < len(args) {
		return args[i]
	}
	return lug.Nil
}

// applySchemaOptions reads the shared constructor tail: an optional description
// string followed by an options table (currently only `optional = true`).
func applySchemaOptions(kind string, t *lug.Table, description, opts lug.Value) error {
	if !description.IsNil() {
		text, ok := lug.AsString(description)
		if !ok {
			return fmt.Errorf("schema.%s description must be a string", kind)
		}
		t.Set(lug.String("description"), lug.String(text))
	}
	if opts.IsNil() {
		return nil
	}
	options := opts.Table()
	if options == nil {
		return fmt.Errorf("schema.%s options must be a table", kind)
	}
	for key, value, ok := options.Next(lug.Nil); ok; key, value, ok = options.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || name != "optional" {
			return fmt.Errorf("schema.%s options has unknown field %q", kind, name)
		}
		optional, ok := lug.AsBool(value)
		if !ok {
			return fmt.Errorf("schema.%s options optional must be a boolean", kind)
		}
		if optional {
			t.Set(lug.String("optional"), lug.Bool(true))
		}
	}
	return nil
}

// scalarSchema builds a leaf schema: (description?, options?).
func scalarSchema(args []lug.Value, kind string) (lug.Value, error) {
	if len(args) > 2 {
		return lug.Nil, fmt.Errorf("schema.%s expects an optional description and options", kind)
	}
	t := schemaTable(kind)
	if err := applySchemaOptions(kind, t, argOrNil(args, 0), argOrNil(args, 1)); err != nil {
		return lug.Nil, err
	}
	return lug.TableVal(t), nil
}

// toolInputSchema lets tools declare `input = { field = schema }`: a plain
// fields table (no schema marker) is wrapped as an object schema.
func toolInputSchema(value lug.Value) lug.Value {
	t := value.Table()
	if t == nil || !t.Get(lug.String(schemaMarker)).IsNil() {
		return value
	}
	obj := schemaTable("object")
	obj.Set(lug.String("fields"), value)
	return lug.TableVal(obj)
}

func compileSchema(value lug.Value, path string) (*luaSchema, error) {
	table := value.Table()
	if table == nil {
		return nil, fmt.Errorf("%s must be a schema", path)
	}
	kind, ok := lug.AsString(table.Get(lug.String(schemaMarker)))
	if !ok {
		return nil, fmt.Errorf("%s is not a schema", path)
	}
	result := &luaSchema{kind: kind}
	if description := table.Get(lug.String("description")); !description.IsNil() {
		var ok bool
		result.description, ok = lug.AsString(description)
		if !ok {
			return nil, fmt.Errorf("%s description must be a string", path)
		}
	}
	if flag := table.Get(lug.String("optional")); !flag.IsNil() {
		var ok bool
		result.optional, ok = lug.AsBool(flag)
		if !ok {
			return nil, fmt.Errorf("%s optional must be a boolean", path)
		}
	}
	switch kind {
	case "string", "integer", "number", "boolean":
	case "enum":
		values := table.Get(lug.String("values")).Table()
		if values == nil || values.Len() == 0 {
			return nil, fmt.Errorf("%s enum values must be a non-empty array", path)
		}
		result.enum = make([]any, values.Len())
		for i := range result.enum {
			result.enum[i] = luaScalar(values.Get(lug.Int(int64(i + 1))))
			if result.enum[i] == nil {
				return nil, fmt.Errorf("%s enum values must be scalar", path)
			}
		}
	case "array":
		var err error
		result.item, err = compileSchema(table.Get(lug.String("item")), path+" item")
		if err != nil {
			return nil, err
		}
	case "object":
		fields := table.Get(lug.String("fields")).Table()
		if fields == nil {
			return nil, fmt.Errorf("%s fields must be a table", path)
		}
		result.fields = make(map[string]*luaSchema)
		for key, value, ok := fields.Next(lug.Nil); ok; key, value, ok = fields.Next(key) {
			name, isString := lug.AsString(key)
			if !isString || name == "" {
				return nil, fmt.Errorf("%s field names must be non-empty strings", path)
			}
			field, err := compileSchema(value, path+"."+name)
			if err != nil {
				return nil, err
			}
			if _, exists := result.fields[name]; exists {
				return nil, fmt.Errorf("%s has duplicate field %q", path, name)
			}
			result.fields[name] = field
		}
	default:
		return nil, fmt.Errorf("%s has unknown schema kind %q", path, kind)
	}
	return result, nil
}

func luaScalar(value lug.Value) any {
	switch value.Type() {
	case "string":
		return value.Str()
	case "number":
		return value.Num()
	case "boolean":
		return value.BoolVal()
	default:
		return nil
	}
}

func schemaParameters(schema *luaSchema) (*core.FunctionParameters, error) {
	if schema == nil || schema.kind != "object" || schema.optional {
		return nil, errors.New("input schema must be a non-optional object")
	}
	properties := make(core.Object, len(schema.fields))
	params := &core.FunctionParameters{Type: "object", Properties: properties}
	for name, field := range schema.fields {
		properties[name] = schemaDefinition(field)
		if !field.optional {
			params.Required = append(params.Required, name)
		}
	}
	sort.Strings(params.Required)
	return params, nil
}

func schemaDefinition(schema *luaSchema) map[string]any {
	definition := map[string]any{"type": schema.kind}
	if schema.description != "" {
		definition["description"] = schema.description
	}
	switch schema.kind {
	case "enum":
		definition["enum"] = schema.enum
	case "array":
		definition["items"] = schemaDefinition(schema.item)
	case "object":
		properties := make(map[string]any, len(schema.fields))
		required := make([]string, 0, len(schema.fields))
		for name, field := range schema.fields {
			properties[name] = schemaDefinition(field)
			if !field.optional {
				required = append(required, name)
			}
		}
		sort.Strings(required)
		definition["properties"] = properties
		if len(required) != 0 {
			definition["required"] = required
		}
	}
	return definition
}

func decodeInput(raw json.RawMessage, schema *luaSchema) (lug.Value, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var input any
	if err := decoder.Decode(&input); err != nil {
		return lug.Nil, fmt.Errorf("invalid JSON input: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return lug.Nil, errors.New("invalid JSON input: multiple documents")
		}
		return lug.Nil, fmt.Errorf("invalid JSON input: %w", err)
	}
	if err := validateJSON(input, schema, "input"); err != nil {
		return lug.Nil, err
	}
	return jsonValue(input)
}

func validateJSON(value any, schema *luaSchema, path string) error {
	if value == nil {
		return fmt.Errorf("%s must be %s, got null", path, schema.kind)
	}
	if schema.kind == "object" {
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s must be object", path)
		}
		for name, field := range schema.fields {
			child, exists := object[name]
			if !exists {
				if field.optional {
					continue
				}
				return fmt.Errorf("%s.%s is required", path, name)
			}
			if err := validateJSON(child, field, path+"."+name); err != nil {
				return err
			}
		}
		return nil
	}
	if schema.kind == "array" {
		array, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s must be array", path)
		}
		for i, child := range array {
			if err := validateJSON(child, schema.item, fmt.Sprintf("%s[%d]", path, i+1)); err != nil {
				return err
			}
		}
		return nil
	}
	switch schema.kind {
	case "string":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s must be string", path)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be boolean", path)
		}
	case "number":
		if _, ok := value.(float64); !ok {
			return fmt.Errorf("%s must be number", path)
		}
	case "integer":
		number, ok := value.(float64)
		if !ok || number != float64(int64(number)) {
			return fmt.Errorf("%s must be integer", path)
		}
	case "enum":
		if slices.Contains(schema.enum, value) {
			return nil
		}
		return fmt.Errorf("%s is not an allowed enum value", path)
	}
	return nil
}

func jsonValue(value any) (lug.Value, error) {
	switch value := value.(type) {
	case nil:
		return lug.Nil, nil
	case string:
		return lug.String(value), nil
	case bool:
		return lug.Bool(value), nil
	case float64:
		return lug.Number(value), nil
	case []any:
		table := lug.NewTableCap(len(value), 0)
		for i, child := range value {
			converted, err := jsonValue(child)
			if err != nil {
				return lug.Nil, err
			}
			table.Set(lug.Int(int64(i+1)), converted)
		}
		return lug.TableVal(table), nil
	case map[string]any:
		table := lug.NewTableCap(0, len(value))
		for key, child := range value {
			converted, err := jsonValue(child)
			if err != nil {
				return lug.Nil, err
			}
			table.Set(lug.String(key), converted)
		}
		return lug.TableVal(table), nil
	default:
		return lug.Nil, fmt.Errorf("unsupported JSON value %T", value)
	}
}

func parseTool(table *lug.Table) (pendingTool, error) {
	allowed := map[string]bool{"name": true, "description": true, "input": true, "readable": true, "run": true}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || !allowed[name] {
			return pendingTool{}, fmt.Errorf("tool has unknown field %q", name)
		}
	}
	name, ok := lug.AsString(table.Get(lug.String("name")))
	if !ok || name == "" || !toolNamePattern.MatchString(name) {
		return pendingTool{}, errors.New("tool name must match [a-zA-Z0-9_.-]+ and be non-empty")
	}
	description, ok := lug.AsString(table.Get(lug.String("description")))
	if !ok {
		return pendingTool{}, fmt.Errorf("tool %q description must be a string", name)
	}
	schema, err := compileSchema(toolInputSchema(table.Get(lug.String("input"))), "tool "+name+" input")
	if err != nil {
		return pendingTool{}, err
	}

	params, err := schemaParameters(schema)
	if err != nil {
		return pendingTool{}, fmt.Errorf("tool %q: %w", name, err)
	}
	run := table.Get(lug.String("run"))
	if run.Type() != "function" {
		return pendingTool{}, fmt.Errorf("tool %q run must be a function", name)
	}
	readable := false
	if value := table.Get(lug.String("readable")); !value.IsNil() {
		var readableOK bool
		readable, readableOK = lug.AsBool(value)
		if !readableOK {
			return pendingTool{}, fmt.Errorf("tool %q readable must be boolean", name)
		}
	}
	return pendingTool{
		definition: core.ToolDefinition{Name: name, Description: description, Params: params, Readable: readable},
		schema:     schema,
		run:        run,
	}, nil
}

func (p pendingTool) tool(runtime *PluginRuntime) tooldef.Tool {
	return tooldef.Tool{
		Definition: p.definition,
		Run: func(ctx context.Context, input json.RawMessage) (result tooldef.Result, err error) {
			luaInput, err := decodeInput(input, p.schema)
			if err != nil {
				return tooldef.Result{}, err
			}
			return runtime.invoke(ctx, p.run, luaInput)
		},
	}
}
