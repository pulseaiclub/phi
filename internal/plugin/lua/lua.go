// Package lua contains generic helpers for interacting with Lua values.
package lua

import (
	"errors"
	"fmt"
	"math"

	"github.com/pulseaiclub/lug"
	lugruntime "github.com/pulseaiclub/lug/runtime"
)

// BindTemp returns a native Lua callback without exposing a temporary global.
// Clear name to retain the private-global cleanup contract for existing callers.
func BindTemp(env *lug.Env, name string, fn func(args ...lug.Value) (lug.Value, error)) lug.Value {
	env.Set(name, lug.Nil)
	return lugruntime.NewClosure(func(_ *lug.Env, args []lug.Value) []lug.Value {
		value, err := fn(args...)
		if err != nil {
			lugruntime.ErrorString(err.Error())
		}
		return []lug.Value{value}
	}, name)
}

// DenseArray reads a dense 1..n Lua array. Len only counts the dense part, so
// holes or stray hash keys must be rejected before reading by index.
func DenseArray(value lug.Value) ([]lug.Value, error) {
	t := value.Table()
	if t == nil {
		return nil, errors.New("expected an array with consecutive integer keys starting at 1")
	}
	seen := make(map[int64]bool)
	for key, _, ok := t.Next(lug.Nil); ok; key, _, ok = t.Next(key) {
		index, integral := lug.AsInt(key)
		if !integral || index < 1 || seen[index] {
			return nil, errors.New("expected an array with consecutive integer keys starting at 1")
		}
		seen[index] = true
	}
	items := make([]lug.Value, len(seen))
	for i := range items {
		items[i] = t.Get(lug.Int(int64(i + 1)))
	}
	return items, nil
}

// PositiveInt validates a Lua value as a positive integer.
func PositiveInt(value lug.Value, field string) (int, error) {
	number := value.Num()
	// MaxInt rounds up as a float64; the exclusive bound is exactly representable.
	const intLimit = math.MaxInt + 1
	if value.Type() != "number" || number < 1 || number >= intLimit || math.Trunc(number) != number {
		return 0, fmt.Errorf("%s must be a positive integer", field)
	}
	return int(number), nil
}
