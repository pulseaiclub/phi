package kinds

import (
	"math"
	"strings"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
)

func TestStreamAccumulatorRejectedEmitDoesNotMutate(t *testing.T) {
	env := lug.New()
	t.Cleanup(func() { require.NoError(t, env.Close()) })
	var acc streamAccumulator
	lug.Bind(env, "emit", func(args ...lug.Value) (lug.Value, error) {
		_, err := acc.event(args[0])
		return lug.Nil, err
	})
	_, err := lug.DoString(env, `
local usage = { prompt_tokens = 1, completion_tokens = 2, total_tokens = 3 }
local calls = { { id = "original", name = "read", arguments = "{}" } }
emit({ content = "original content" })
emit({ reasoning = "original reasoning" })
emit({ usage = usage })
emit({ tool_calls = calls })
`)
	require.NoError(t, err)
	before := acc.finalEvent()
	_, err = lug.DoString(env, `
local usage = { prompt_tokens = 10, completion_tokens = 20, total_tokens = 30 }
local calls = { { id = "rejected", name = "write", arguments = "{}" } }
local fields = { content = "bad", reasoning = "bad", usage = usage, tool_calls = calls }
for name, value in pairs(fields) do
  for other, otherValue in pairs(fields) do
    if name ~= other then
      assert(not pcall(emit, { [name] = value, [other] = otherValue }))
    end
  end
  assert(not pcall(emit, { [name] = value, unknown = true }))
  assert(not pcall(emit, { [name] = value, [1] = true }))
end
assert(not pcall(emit, {}))
assert(not pcall(emit, "not a table"))
assert(not pcall(emit, { [1] = "bad" }))
assert(not pcall(emit, { unknown = true }))
assert(not pcall(emit, { content = "" }))
assert(not pcall(emit, { reasoning = false }))
assert(not pcall(emit, { usage = { prompt_tokens = 99 } }))
assert(not pcall(emit, { tool_calls = {
  { id = "rejected", name = "write", arguments = "{}" },
  { id = "invalid", name = "write", arguments = "not json" },
} }))
`)
	require.NoError(t, err)
	require.Equal(t, before, acc.finalEvent())

	_, err = lug.DoString(env, `emit({ content = " recovered" })`)
	require.NoError(t, err)
	require.Equal(t, "original content recovered", acc.finalEvent().Final.Content)
}

func TestParseUsage(t *testing.T) {
	valid := func() *lug.Table {
		table := lug.NewTable()
		table.Set(lug.String("prompt_tokens"), lug.Int(12))
		table.Set(lug.String("completion_tokens"), lug.Int(8))
		table.Set(lug.String("total_tokens"), lug.Int(20))
		return table
	}
	t.Run("valid", func(t *testing.T) {
		usage, err := parseUsage(lug.TableVal(valid()))
		require.NoError(t, err)
		require.Equal(t, core.Usage{PromptTokens: 12, CompletionTokens: 8, TotalTokens: 20}, usage)
	})
	for _, field := range []string{"prompt_tokens", "completion_tokens", "total_tokens"} {
		t.Run(field, func(t *testing.T) {
			table := valid()
			table.Set(lug.String(field), lug.Int(0))
			usage, err := parseUsage(lug.TableVal(table))
			require.NoError(t, err)
			want := core.Usage{PromptTokens: 12, CompletionTokens: 8, TotalTokens: 20}
			switch field {
			case "prompt_tokens":
				want.PromptTokens = 0
			case "completion_tokens":
				want.CompletionTokens = 0
			case "total_tokens":
				want.TotalTokens = 0
			}
			require.Equal(t, want, usage)
			for name, value := range map[string]lug.Value{
				"missing": lug.Nil, "negative": lug.Int(-1), "fraction": lug.Number(1.5),
				"string": lug.String("12"), "boolean": lug.Bool(true), "table": lug.TableVal(lug.NewTable()),
				"nan": lug.Number(math.NaN()), "infinity": lug.Number(math.Inf(1)),
				"negative infinity": lug.Number(math.Inf(-1)),
				"overflow":          lug.Number(math.Exp2(63)),
			} {
				t.Run(name, func(t *testing.T) {
					table := valid()
					table.Set(lug.String(field), value)
					usage, err := parseUsage(lug.TableVal(table))
					require.Error(t, err)
					require.Equal(t, core.Usage{}, usage)
				})
			}
		})
	}
	for name, value := range map[string]lug.Value{
		"not table": lug.String("usage"), "empty": lug.TableVal(lug.NewTable()),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseUsage(value)
			require.Error(t, err)
		})
	}
	for _, key := range []lug.Value{lug.String("extra"), lug.Int(1)} {
		table := valid()
		table.Set(key, lug.Int(0))
		_, err := parseUsage(lug.TableVal(table))
		require.Error(t, err)
	}
}

func BenchmarkParseUsage(b *testing.B) {
	table := lug.NewTable()
	table.Set(lug.String("prompt_tokens"), lug.Int(12))
	table.Set(lug.String("completion_tokens"), lug.Int(8))
	table.Set(lug.String("total_tokens"), lug.Int(20))
	value := lug.TableVal(table)

	b.ReportAllocs()
	for b.Loop() {
		usage, err := parseUsage(value)
		if err != nil {
			require.NoError(b, err)
		}
		if usage.PromptTokens != 12 || usage.CompletionTokens != 8 || usage.TotalTokens != 20 {
			require.Equal(b, 12, usage.PromptTokens)
			require.Equal(b, 8, usage.CompletionTokens)
			require.Equal(b, 20, usage.TotalTokens)
		}
	}
}

func BenchmarkStreamAccumulator(b *testing.B) {
	const delta = "a streamed text delta"
	content := lug.NewTable()
	content.Set(lug.String("content"), lug.String(delta))
	reasoning := lug.NewTable()
	reasoning.Set(lug.String("reasoning"), lug.String(delta))

	b.ReportAllocs()
	var text, thought string
	for b.Loop() {
		var acc streamAccumulator
		for range 4096 {
			if _, err := acc.event(lug.TableVal(content)); err != nil {
				require.NoError(b, err)
			}
			if _, err := acc.event(lug.TableVal(reasoning)); err != nil {
				require.NoError(b, err)
			}
		}
		msg := acc.finalEvent().Final
		text, thought = msg.Content, msg.ReasoningContent
	}
	want := strings.Repeat(delta, 4096)
	require.Equal(b, want, text)
	require.Equal(b, want, thought)
}
