package kinds

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
)

func TestChatClientFreshToolSchemas(t *testing.T) {
	env := lug.New()
	runtime := &pluginruntime.PluginRuntime{Metadata: pluginruntime.Metadata{ID: "test", API: 1}, Env: env}
	t.Cleanup(func() { require.NoError(t, runtime.Close()) })
	functions, err := lug.DoString(env, `
local previous
return function(request, emit)
  local tools = request.tools
  local tool = tools[1]
  local params = tool.parameters
  local property = params.properties.path
  assert(tool.name == "read")
  assert(params.required[1] == "path")
  assert(property.enum[1] == nil and property.enum[2].value == "original")
  assert(getmetatable(property) == nil)
  assert(next(tools[2].parameters.properties) == nil)
  assert(tools[2].parameters.required == nil)
  assert(tools[3].parameters == nil)
  if previous then
    assert(previous ~= tools and previous[1].name == "changed")
  end
  tool.name = "changed"
  params.required[1] = "changed"
  property.enum[2].value = "changed"
  tools[2].parameters.properties.path = true
  setmetatable(property, {})
  previous = tools
  emit({content = "ok"})
end`)
	require.NoError(t, err)
	require.Len(t, functions, 1)

	choice := map[string]any{"value": "original"}
	params := &core.FunctionParameters{
		Type:       "object",
		Properties: core.Object{"path": map[string]any{"enum": []any{nil, choice}}},
		Required:   []string{"path"},
	}
	model := ChatModel{runtime: runtime, stream: functions[0]}
	client := model.Client([]core.ToolDefinition{
		{Name: "read", Params: params},
		{Name: "empty", Params: &core.FunctionParameters{Type: "object"}},
		{Name: "no_params"},
	}, "")
	choice["value"] = "changed by host"
	params.Required[0] = "changed by host"
	for range 2 {
		var content string
		for event, err := range client.Stream(t.Context(), nil) {
			require.NoError(t, err)
			if event.Type == core.StreamEventTypeDone {
				content = event.Final.Content
			}
		}
		require.Equal(t, "ok", content)
	}
}

func TestChatClientToolSchemaErrorAtRequest(t *testing.T) {
	client := (ChatModel{}).Client([]core.ToolDefinition{{
		Name: "invalid", Params: &core.FunctionParameters{Properties: core.Object{"path": uint(1)}},
	}}, "")
	var errs []error
	for _, err := range client.Stream(t.Context(), nil) {
		errs = append(errs, err)
	}
	require.Len(t, errs, 1)
	require.EqualError(t, errs[0], `tools[1] "invalid": unsupported value type uint`)
}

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
	client := (ChatModel{runtime: runtime, stream: functions[0]}).Client(nil, "")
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
