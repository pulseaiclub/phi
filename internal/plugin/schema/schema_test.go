package schema

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/require"
)

func TestSchemaDecodeNestedErrorPaths(t *testing.T) {
	s := &Schema{kind: "object", fields: map[string]*Schema{
		"rows": {kind: "array", item: &Schema{kind: "object", fields: map[string]*Schema{
			"values": {kind: "array", item: &Schema{kind: "integer"}},
		}}},
	}}
	for _, tc := range []struct {
		name  string
		value any
		want  string
	}{
		{"wrong_type", "bad", "input.rows[11].values[12] must be integer"},
		{"null_hole", nil, "input.rows[11].values[12] must be integer, got null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := make([]any, 11)
			for i := range rows {
				rows[i] = map[string]any{"values": []int{1}}
			}
			values := make([]any, 12)
			for i := range values {
				values[i] = i + 1
			}
			values[11] = tc.value
			rows[10] = map[string]any{"values": values}
			raw, err := json.Marshal(map[string]any{"rows": rows})
			require.NoError(t, err)
			value, err := s.Decode(raw)
			require.EqualError(t, err, tc.want)
			require.True(t, value.IsNil())
		})
	}
}

func TestSchemaDecodeDeepRequiredPath(t *testing.T) {
	const field = "nested_object"
	s := &Schema{kind: "object", fields: map[string]*Schema{"count": {kind: "integer"}}}
	for range 12 {
		s = &Schema{kind: "object", fields: map[string]*Schema{field: s}}
	}
	raw := strings.Repeat(`{"`+field+`":`, 12) + `{}` + strings.Repeat(`}`, 12)
	value, err := s.Decode([]byte(raw))
	require.EqualError(t, err, "input"+strings.Repeat("."+field, 12)+".count is required")
	require.True(t, value.IsNil())
}

func TestSchemaDecodeOptional(t *testing.T) {
	s := &Schema{kind: "object", fields: map[string]*Schema{
		"note": {kind: "string", optional: true},
	}}
	t.Run("missing", func(t *testing.T) {
		value, err := s.Decode([]byte(`{}`))
		require.NoError(t, err)
		require.NotNil(t, value.Table())
		require.True(t, value.Table().Get(lug.String("note")).IsNil())
	})
	t.Run("present", func(t *testing.T) {
		value, err := s.Decode([]byte(`{"note":"hello"}`))
		require.NoError(t, err)
		require.Equal(t, "hello", value.Table().Get(lug.String("note")).Str())
	})
	t.Run("null", func(t *testing.T) {
		value, err := s.Decode([]byte(`{"note":null}`))
		require.EqualError(t, err, "input.note must be string, got null")
		require.True(t, value.IsNil())
	})
}

func TestSchemaDecodeInvalidJSON(t *testing.T) {
	s := &Schema{kind: "object"}
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"empty", " \n\t", "invalid JSON input: EOF"},
		{"truncated", `{"x":`, "invalid JSON input: unexpected EOF"},
		{
			"overflow", `{"unknown":1e309}`,
			"invalid JSON input: json: cannot unmarshal number 1e309 into Go value of type float64",
		},
		{
			"overflow_before_duplicate", `{"x":1e309,"x":1}`,
			"invalid JSON input: json: cannot unmarshal number 1e309 into Go value of type float64",
		},
		{"root_null", `null`, "input must be object, got null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := s.Decode([]byte(tc.raw))
			require.EqualError(t, err, tc.want)
			require.True(t, value.IsNil())
		})
	}
}

func TestSchemaDecodeTrailingDocuments(t *testing.T) {
	s := &Schema{kind: "object"}
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"valid_object", `{} {}`, "invalid JSON input: multiple documents"},
		{"valid_null", `{} null`, "invalid JSON input: multiple documents"},
		{"malformed", `{} {`, "invalid JSON input: unexpected EOF"},
		{"invalid_token", `{} !`, "invalid JSON input: invalid character '!' looking for beginning of value"},
		{
			"overflow", `{} 1e309`,
			"invalid JSON input: json: cannot unmarshal number 1e309 into Go value of type float64",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := s.Decode([]byte(tc.raw))
			require.EqualError(t, err, tc.want)
			require.True(t, value.IsNil())
		})
	}
	value, err := s.Decode([]byte("{} \n\t"))
	require.NoError(t, err)
	require.NotNil(t, value.Table())
}

func TestSchemaDecodeUnknownNestedFieldsAndFreshTables(t *testing.T) {
	s := &Schema{kind: "object", fields: map[string]*Schema{
		"nested": {kind: "object", fields: map[string]*Schema{"count": {kind: "integer"}}},
	}}
	raw := []byte(`{"nested":{"count":3,"extra":{"holes":[1,null,3],"null":null}}}`)
	first, err := s.Decode(raw)
	require.NoError(t, err)
	nested := first.Table().Get(lug.String("nested")).Table()
	require.NotNil(t, nested)
	require.Equal(t, float64(3), nested.Get(lug.String("count")).Num())
	extra := nested.Get(lug.String("extra")).Table()
	require.NotNil(t, extra)
	require.True(t, extra.Get(lug.String("null")).IsNil())
	holes := extra.Get(lug.String("holes")).Table()
	require.NotNil(t, holes)
	require.Equal(t, float64(1), holes.Get(lug.Int(1)).Num())
	require.True(t, holes.Get(lug.Int(2)).IsNil())
	require.Equal(t, float64(3), holes.Get(lug.Int(3)).Num())

	nested.Set(lug.String("count"), lug.Int(99))
	holes.Set(lug.Int(1), lug.Int(99))
	second, err := s.Decode(raw)
	require.NoError(t, err)
	require.NotSame(t, first.Table(), second.Table())
	secondNested := second.Table().Get(lug.String("nested")).Table()
	require.NotNil(t, secondNested)
	require.NotSame(t, nested, secondNested)
	require.Equal(t, float64(3), secondNested.Get(lug.String("count")).Num())
	secondExtra := secondNested.Get(lug.String("extra")).Table()
	require.NotNil(t, secondExtra)
	require.NotSame(t, extra, secondExtra)
	secondHoles := secondExtra.Get(lug.String("holes")).Table()
	require.NotNil(t, secondHoles)
	require.NotSame(t, holes, secondHoles)
	require.Equal(t, float64(1), secondHoles.Get(lug.Int(1)).Num())
	require.True(t, secondHoles.Get(lug.Int(2)).IsNil())
	require.Equal(t, float64(3), secondHoles.Get(lug.Int(3)).Num())
}

func TestSchemaDecodeDuplicateKeysAndFloat64(t *testing.T) {
	s := &Schema{kind: "object", fields: map[string]*Schema{
		"count": {kind: "integer"},
		"zero":  {kind: "number"},
		"level": {kind: "enum", enum: []any{float64(0.25)}},
	}}
	value, err := s.Decode([]byte(`{
		"count":"ignored","count":9007199254740993,"zero":-0,"level":25e-2,
		"extra":{"old":1},"extra":{"new":2},"removed":true,"removed":null
	}`))
	require.NoError(t, err)
	table := value.Table()
	require.NotNil(t, table)
	require.Equal(t, float64(9007199254740992), table.Get(lug.String("count")).Num())
	require.True(t, math.Signbit(table.Get(lug.String("zero")).Num()))
	require.Equal(t, 0.25, table.Get(lug.String("level")).Num())
	extra := table.Get(lug.String("extra")).Table()
	require.NotNil(t, extra)
	require.True(t, extra.Get(lug.String("old")).IsNil())
	require.Equal(t, float64(2), extra.Get(lug.String("new")).Num())
	require.True(t, table.Get(lug.String("removed")).IsNil())
}

func TestSchemaParametersEnumJSONType(t *testing.T) {
	s := &Schema{kind: "object", fields: map[string]*Schema{
		"text":   {kind: "enum", enum: []any{"fast", "slow"}},
		"level":  {kind: "enum", enum: []any{float64(1), float64(2.5)}},
		"flag":   {kind: "enum", enum: []any{true, false}},
		"mixed":  {kind: "enum", optional: true, enum: []any{"auto", float64(1)}},
		"labels": {kind: "array", item: &Schema{kind: "enum", enum: []any{"a", "b"}}},
	}}
	params, err := s.Parameters()
	require.NoError(t, err)
	require.Equal(t, []string{"flag", "labels", "level", "text"}, params.Required)
	require.Equal(t, map[string]any{"type": "string", "enum": []any{"fast", "slow"}}, params.Properties["text"])
	require.Equal(
		t,
		map[string]any{"type": "number", "enum": []any{float64(1), float64(2.5)}},
		params.Properties["level"],
	)
	require.Equal(t, map[string]any{"type": "boolean", "enum": []any{true, false}}, params.Properties["flag"])
	require.Equal(t, map[string]any{"enum": []any{"auto", float64(1)}}, params.Properties["mixed"])
	require.Equal(t, map[string]any{
		"type":  "array",
		"items": map[string]any{"type": "string", "enum": []any{"a", "b"}},
	}, params.Properties["labels"])
}

func BenchmarkSchemaDecode(b *testing.B) {
	integer := &Schema{kind: "integer"}
	integers := &Schema{kind: "array", item: integer}
	values := make([]int, 128)
	for i := range values {
		values[i] = i + 1
	}
	rows := make([]any, 16)
	for i := range rows {
		rows[i] = map[string]any{"name": "row", "values": values[:8]}
	}
	cases := []struct {
		name  string
		s     *Schema
		input any
	}{
		{
			name: "flat",
			s: &Schema{kind: "object", fields: map[string]*Schema{
				"name": {kind: "string"}, "count": integer, "enabled": {kind: "boolean"},
			}},
			input: map[string]any{"name": "example", "count": 42, "enabled": true},
		},
		{
			name: "integer_array_128",
			s: &Schema{kind: "object", fields: map[string]*Schema{
				"values": integers,
			}},
			input: map[string]any{"values": values},
		},
		{
			name: "nested_object_arrays",
			s: &Schema{kind: "object", fields: map[string]*Schema{
				"rows": {kind: "array", item: &Schema{kind: "object", fields: map[string]*Schema{
					"name": {kind: "string"}, "values": integers,
				}}},
			}},
			input: map[string]any{"rows": rows},
		},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.input)
		require.NoError(b, err)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				_, err := tc.s.Decode(raw)
				if err != nil {
					require.NoError(b, err)
				}
			}
		})
	}
}
