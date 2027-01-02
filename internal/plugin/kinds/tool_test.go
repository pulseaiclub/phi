package kinds

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
	"github.com/pulseaiclub/phi/internal/plugin/schema"
)

func TestPluginToolRejectsInputBeforeInvokingLua(t *testing.T) {
	env := lug.New()
	runtime := &pluginruntime.PluginRuntime{Env: env}
	t.Cleanup(func() { require.NoError(t, runtime.Close()) })
	env.Set("schema", lug.TableVal(schema.API(env)))
	values, err := lug.DoString(env, `
local calls = 0
return {
  name = "validate", description = "validate before running",
  input = { value = schema.string(), note = schema.string(nil, {optional = true}) },
  run = function(input)
    calls = calls + 1
    return input.value .. ":" .. input.extra.label .. ":" .. tostring(calls)
  end,
}`)
	require.NoError(t, err)
	tool, err := parseTool(values[0].Table(), runtime)
	require.NoError(t, err)
	for _, input := range []string{
		`{"value":1}`, `{"value":"ok","note":null}`, `{"value":"ok"} {}`,
	} {
		_, err = tool.Run(t.Context(), json.RawMessage(input))
		require.Error(t, err)
	}
	result, err := tool.Run(t.Context(), json.RawMessage(`{"value":"ok","extra":{"label":"kept"}}`))
	require.NoError(t, err)
	require.Equal(t, "ok:kept:1", result.Content)
}

func TestPluginToolDetachesSharedTableResult(t *testing.T) {
	env := lug.New()
	runtime := &pluginruntime.PluginRuntime{Env: env}
	t.Cleanup(func() { require.NoError(t, runtime.Close()) })
	values, err := lug.DoString(env, `
local result = {}
return function(content)
  result.content = content
  return result
end`)
	require.NoError(t, err)

	var wg sync.WaitGroup
	for _, content := range []string{"first", "second"} {
		wg.Go(func() {
			for range 32 {
				result, err := invokeTool(t.Context(), runtime, values[0], lug.String(content))
				if !assert.NoError(t, err) || !assert.Equal(t, content, result.Content) {
					return
				}
			}
		})
	}
	wg.Wait()
}

func BenchmarkPluginTool(b *testing.B) {
	for _, tc := range []struct {
		name, input, fields string
	}{
		{"scalar", `{"value":"hello"}`, `value = schema.string()`},
		{"array", `{"values":[` + strings.Repeat("1,", 127) + `1]}`, `values = schema.array(schema.integer())`},
		{"nested", `{"rows":[` + strings.Repeat(`{"values":[1,2,3,4]},`, 31) + `{"values":[1,2,3,4]}]}`, `rows = schema.array(schema.object({values = schema.array(schema.integer())}))`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			env := lug.New()
			runtime := &pluginruntime.PluginRuntime{Env: env}
			b.Cleanup(func() { require.NoError(b, runtime.Close()) })
			env.Set("schema", lug.TableVal(schema.API(env)))
			values, err := lug.DoString(env, `return {
name = "bench", description = "benchmark", input = {`+tc.fields+`},
run = function(input) return "ok" end
}`)
			require.NoError(b, err)
			tool, err := parseTool(values[0].Table(), runtime)
			require.NoError(b, err)
			input := json.RawMessage(tc.input)
			ctx := b.Context()
			result, err := tool.Run(ctx, input)
			require.NoError(b, err)
			require.Equal(b, "ok", result.Content)
			b.ReportAllocs()
			for b.Loop() {
				result, err = tool.Run(ctx, input)
				if err != nil {
					require.NoError(b, err)
				}
			}
			require.Equal(b, "ok", result.Content)
		})
	}
}
