package loader

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

func TestRegistryReportsConflictsInDeclarationOrder(t *testing.T) {
	r := registry[string]{label: "tool name", key: func(s string) string { return s }}
	for i, name := range []string{"a", "b", "b", "unique", "a"} {
		r.values = append(r.values, name)
		r.runtimes = append(r.runtimes, &pluginruntime.PluginRuntime{
			Metadata: pluginruntime.Metadata{ID: strconv.Itoa(i)},
		})
	}
	snapshot := &Snapshot{}
	bad := make(map[*pluginruntime.PluginRuntime]bool)
	r.register(snapshot, bad)
	require.Len(t, snapshot.Diagnostics, 4)
	for i, id := range []string{"0", "4", "1", "2"} {
		require.Equal(t, id, snapshot.Diagnostics[i].PluginID)
	}
	r.filter(bad)
	require.Equal(t, []string{"unique"}, r.values)
	require.Equal(t, "3", r.runtimes[0].Metadata.ID)
}

func BenchmarkRegistryRegisterUnique(b *testing.B) {
	r := registry[string]{label: "tool name", key: func(s string) string { return s }}
	for i := range 256 {
		r.values = append(r.values, strconv.Itoa(i))
	}
	snapshot := &Snapshot{}
	bad := make(map[*pluginruntime.PluginRuntime]bool)
	b.ReportAllocs()
	for b.Loop() {
		r.register(snapshot, bad)
	}
	require.Empty(b, snapshot.Diagnostics)
}
