package lua

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/pulseaiclub/lug"
	"github.com/pulseaiclub/lug/runtime"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
)

func (r *Runtime) bindBridge() {
	bridge := lug.NewTable()
	bridge.Set(lug.String("register_model"), lug.ValueOf(r.registerModel))
	bridge.Set(lug.String("sse"), lug.ValueOf(r.sse))
	bridge.Set(lug.String("json_decode"), lug.ValueOf(jsonDecode))
	r.env.Set("phi", lug.TableVal(bridge))
}

func (r *Runtime) registerModel(definition *lug.Table) error {
	model := ext.Model{
		Name:          textField(definition, "name"),
		Conn:          textField(definition, "conn"),
		API:           textField(definition, "api"),
		BaseURL:       textField(definition, "base_url"),
		APIKey:        textField(definition, "api_key"),
		Preset:        textField(definition, "preset"),
		ContextWindow: intField(definition, "context_window"),
		ImageEnabled:  flagField(definition, "image_enabled"),
		ThinkEnabled:  flagField(definition, "think_enabled"),
		ThinkLevel:    textField(definition, "think_level"),
	}
	stream := definition.Get(lug.String("stream"))
	if !stream.IsNil() && stream.Closure() == nil {
		return errors.New("model stream must be a function")
	}
	if !stream.IsNil() {
		model.Conn = ext.ConnExt
	}
	if model.Name == "" {
		return errors.New("model name is required")
	}
	if model.Conn != ext.ConnDirect && model.Conn != ext.ConnExt {
		return fmt.Errorf("model %q: conn must be empty or %q", model.Name, ext.ConnExt)
	}
	if model.Conn == ext.ConnExt && stream.IsNil() {
		return fmt.Errorf("model %q: stream function is required", model.Name)
	}
	r.modelsMu.Lock()
	defer r.modelsMu.Unlock()
	if _, exists := r.models[model.Name]; exists {
		return fmt.Errorf("model %q is already registered", model.Name)
	}
	r.models[model.Name] = modelEntry{model: model, stream: stream}
	return nil
}

func textField(table *lug.Table, key string) string {
	if value := table.Get(lug.String(key)); value.IsString() {
		return value.Str()
	}
	return ""
}

func intField(table *lug.Table, key string) int {
	value := table.Get(lug.String(key))
	if value.IsNil() {
		return 0
	}
	n, ok := lug.AsInt(value)
	if !ok {
		return 0
	}
	return int(n)
}

// flagField follows Lua truthiness: only nil and false are false.
func flagField(table *lug.Table, key string) bool {
	return table.Get(lug.String(key)).Truth()
}

// jsonDecode exposes JSON parsing to Lua: an SSE payload arrives as a string,
// and lug ships no JSON library.
func jsonDecode(source string) (lug.Value, error) {
	value, err := decodeJSON([]byte(source))
	if err != nil {
		return lug.Nil, err
	}
	return toLua(value), nil
}

func decodeJSON(source []byte) (any, error) {
	if len(source) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(source, &value); err != nil {
		return nil, err
	}
	return value, nil
}

// jsonField returns raw JSON for a Lua value, or nil when the field is absent.
func jsonField(table *lug.Table, key string) ([]byte, error) {
	value := table.Get(lug.String(key))
	if value.IsNil() {
		return nil, nil
	}
	encoded, err := fromLua(value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	data, err := json.Marshal(encoded)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	return data, nil
}

func toLua(value any) lug.Value {
	switch v := value.(type) {
	case nil:
		return lug.Nil
	case bool:
		return lug.Bool(v)
	case float64:
		return lug.Number(v)
	case string:
		return lug.String(v)
	case []any:
		table := lug.NewTable()
		for i, item := range v {
			table.Set(lug.Number(float64(i+1)), toLua(item))
		}
		return lug.TableVal(table)
	case map[string]any:
		table := lug.NewTable()
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		// Pairs order in lug follows insertion order; sort so scripts see a
		// deterministic table.
		sort.Strings(keys)
		for _, key := range keys {
			table.Set(lug.String(key), toLua(v[key]))
		}
		return lug.TableVal(table)
	default:
		return lug.ValueOf(v)
	}
}

func fromLua(value lug.Value) (any, error) {
	switch value.Kind() {
	case runtime.KindNil:
		return nil, nil
	case runtime.KindBool:
		return value.BoolVal(), nil
	case runtime.KindNumber:
		return value.Num(), nil
	case runtime.KindString:
		return value.Str(), nil
	case runtime.KindTable:
		return tableFromLua(value.Table())
	default:
		return nil, fmt.Errorf("cannot encode a %s value as JSON", value.Type())
	}
}

func tableFromLua(table *lug.Table) (any, error) {
	length := table.Len()
	hasStrings := false
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		switch {
		case key.IsString():
			hasStrings = true
		case key.IsNumber():
			index := key.Num()
			if index != float64(int(index)) || int(index) < 1 || int(index) > length {
				return nil, errors.New("array indices must be 1-based consecutive integers")
			}
		default:
			return nil, fmt.Errorf("cannot encode a %s table key as JSON", key.Type())
		}
	}
	if hasStrings {
		if length > 0 {
			return nil, errors.New("cannot encode a table with both array items and string keys")
		}
		// An empty table is an object: request bodies and options are maps far
		// more often than empty arrays.
		object := make(map[string]any)
		for key, item, ok := table.Next(lug.Nil); ok; key, item, ok = table.Next(key) {
			encoded, err := fromLua(item)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key.Str(), err)
			}
			object[key.Str()] = encoded
		}
		return object, nil
	}
	if length == 0 {
		return map[string]any{}, nil
	}
	array := make([]any, 0, length)
	for i := 1; i <= length; i++ {
		encoded, err := fromLua(table.Get(lug.Number(float64(i))))
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		array = append(array, encoded)
	}
	return array, nil
}
