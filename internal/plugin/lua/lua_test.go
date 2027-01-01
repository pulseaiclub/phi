package lua

import (
	"errors"
	"testing"

	"github.com/pulseaiclub/lug"
	lugruntime "github.com/pulseaiclub/lug/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBindTemp(t *testing.T) {
	t.Run("arguments and result identity", func(t *testing.T) {
		env := lug.New()
		t.Cleanup(func() { require.NoError(t, env.Close()) })
		var received []lug.Value
		callback := BindTemp(env, "private_callback", func(args ...lug.Value) (lug.Value, error) {
			received = append([]lug.Value(nil), args...)
			return args[4], nil
		})
		plugin := lug.NewTable()
		plugin.Set(lug.String("call"), callback)
		env.Set("plugin", lug.TableVal(plugin))
		script, err := lug.CompileUnchecked(`
			local object = { key = "value" }
			local fn = function() return 42 end
			local result = plugin.call(7, "text", false, nil, object, fn, nil)
			return result == object, result.key
		`, "bind_temp_args")
		require.NoError(t, err)
		results, err := script.Run(env)
		require.NoError(t, err)
		assert.Equal(t, []lug.Value{lug.True, lug.String("value")}, results)
		require.Len(t, received, 7)
		assert.Equal(t, []lug.Value{lug.Int(7), lug.String("text"), lug.False, lug.Nil}, received[:4])
		assert.Equal(t, "value", received[4].Table().Get(lug.String("key")).Str())
		values, err := lug.CallErr(env, received[5])
		require.NoError(t, err)
		assert.Equal(t, []lug.Value{lug.Int(42)}, values)
		assert.True(t, received[6].IsNil())
	})

	t.Run("zero arguments and exactly one nil result", func(t *testing.T) {
		env := lug.New()
		t.Cleanup(func() { require.NoError(t, env.Close()) })
		calls := 0
		env.Set("callback", BindTemp(env, "private_callback", func(args ...lug.Value) (lug.Value, error) {
			calls++
			assert.Empty(t, args)
			return lug.Nil, nil
		}))
		results, err := lug.DoString(env, `return select("#", callback()), callback() == nil`)
		require.NoError(t, err)
		assert.Equal(t, []lug.Value{lug.Int(1), lug.True}, results)
		assert.Equal(t, 2, calls)
	})

	t.Run("errors are Lua errors and catchable", func(t *testing.T) {
		env := lug.New()
		t.Cleanup(func() { require.NoError(t, env.Close()) })
		env.Set("callback", BindTemp(env, "private_callback", func(_ ...lug.Value) (lug.Value, error) {
			return lug.String("discarded"), errors.New("callback rejected input")
		}))
		_, err := lug.DoString(env, `return callback()`)
		var luaErr *lugruntime.LuaError
		require.ErrorAs(t, err, &luaErr)
		assert.Equal(t, "callback rejected input", luaErr.Value.Str())
		results, err := lug.DoString(env, `return pcall(callback, "input")`)
		require.NoError(t, err)
		assert.Equal(t, []lug.Value{lug.False, lug.String("callback rejected input")}, results)
	})

	t.Run("temporary global stays invisible", func(t *testing.T) {
		env := lug.New()
		t.Cleanup(func() { require.NoError(t, env.Close()) })
		env.Set("private_callback", lug.String("old value"))
		env.Set("callback", BindTemp(env, "private_callback", func(_ ...lug.Value) (lug.Value, error) {
			return env.Get("private_callback"), nil
		}))
		results, err := lug.DoString(env, `
			return private_callback == nil, rawget(_G, "private_callback") == nil, callback() == nil
		`)
		require.NoError(t, err)
		assert.Equal(t, []lug.Value{lug.True, lug.True, lug.True}, results)
	})
}

func BenchmarkBindTemp(b *testing.B) {
	env := lug.New()
	b.Cleanup(func() { require.NoError(b, env.Close()) })
	env.Set("callback", BindTemp(env, "private_callback", func(args ...lug.Value) (lug.Value, error) {
		return lug.Number(args[0].Num() + args[1].Num()), nil
	}))
	// Compile once so measurements cover Lua-to-Go calls rather than the compiler.
	script, err := lug.CompileUnchecked(`
		local callback = callback
		local total = 0
		for i = 1, 1000 do
			total = total + callback(i, 2)
		end
		return total
	`, "bind_temp_benchmark")
	require.NoError(b, err)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		results, err := script.Run(env)
		require.NoError(b, err)
		require.Equal(b, []lug.Value{lug.Int(502500)}, results)
	}
}
