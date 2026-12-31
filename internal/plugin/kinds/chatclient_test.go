package kinds

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

func BenchmarkChatStream(b *testing.B) {
	env := lug.New()
	runtime := &pluginruntime.PluginRuntime{
		Metadata: pluginruntime.Metadata{ID: "benchmark", API: 1},
		Env:      env,
	}
	b.Cleanup(func() { require.NoError(b, runtime.Close()) })
	functions, err := lug.DoString(env, `
return function(request, emit)
  for i = 1, 1024 do
    emit({ content = "x" })
  end
end`)
	require.NoError(b, err)
	require.Len(b, functions, 1)
	client := &chatClient{model: ChatModel{runtime: runtime, stream: functions[0]}}
	ctx := b.Context()
	messages := []core.Message{{Role: core.RoleUser, Content: "hi"}}
	consume := func() (int, string, error) {
		count := 0
		var content string
		for event, err := range client.Stream(ctx, messages) {
			if err != nil {
				return count, content, err
			}
			count++
			if event.Type == core.StreamEventTypeDone {
				content = event.Final.Content
			}
		}
		return count, content, nil
	}
	want := strings.Repeat("x", 1024)
	count, content, err := consume()
	require.NoError(b, err)
	require.Equal(b, 1025, count)
	require.Equal(b, want, content)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		count, content, err = consume()
		if err != nil {
			require.NoError(b, err)
		}
	}
	b.StopTimer()
	require.Equal(b, 1025, count)
	require.Equal(b, want, content)
}
