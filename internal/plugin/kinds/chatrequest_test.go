package kinds

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pulseaiclub/lug"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"
)

func TestChatMessageTable(t *testing.T) {
	for mask := range 8 {
		t.Run(fmt.Sprintf("optional_%03b", mask), func(t *testing.T) {
			message := core.Message{Role: core.RoleAssistant, Content: "working"}
			if mask&1 != 0 {
				message.ToolCallID = "call-1"
			}
			if mask&2 != 0 {
				message.ToolCalls = []core.ToolCall{{
					ID: "call-2", Function: core.Function{Name: "read", Arguments: `{"path":"a.go"}`},
				}}
			}
			if mask&4 != 0 {
				message.Images = []core.Image{{Data: "aW1hZ2U=", MimeType: "image/png"}}
			}
			table := chatMessageTable(message)
			assert.Equal(t, "assistant", table.Get(lug.String("role")).Str())
			assert.Equal(t, message.Content, table.Get(lug.String("content")).Str())
			id := table.Get(lug.String("tool_call_id"))
			if mask&1 != 0 {
				assert.Equal(t, message.ToolCallID, id.Str())
			} else {
				assert.True(t, id.IsNil())
			}
			calls := table.Get(lug.String("tool_calls"))
			if mask&2 != 0 {
				require.NotNil(t, calls.Table())
				require.Equal(t, 1, calls.Table().Len())
				call := calls.Table().Get(lug.Int(1)).Table()
				require.NotNil(t, call)
				assert.Equal(t, "call-2", call.Get(lug.String("id")).Str())
				assert.Equal(t, "read", call.Get(lug.String("name")).Str())
				assert.JSONEq(t, `{"path":"a.go"}`, call.Get(lug.String("arguments")).Str())
			} else {
				assert.True(t, calls.IsNil())
			}
			images := table.Get(lug.String("images"))
			if mask&4 != 0 {
				require.NotNil(t, images.Table())
				require.Equal(t, 1, images.Table().Len())
				image := images.Table().Get(lug.Int(1)).Table()
				require.NotNil(t, image)
				assert.Equal(t, "aW1hZ2U=", image.Get(lug.String("data")).Str())
				assert.Equal(t, "image/png", image.Get(lug.String("mime_type")).Str())
			} else {
				assert.True(t, images.IsNil())
			}
		})
	}
}

func TestBuildChatRequestRequired(t *testing.T) {
	for _, required := range [][]string{nil, {}, {"z", "a", "m", "b"}} {
		t.Run(fmt.Sprintf("required_%v", required), func(t *testing.T) {
			request, err := buildChatRequest("system", nil, prepareChatTools([]core.ToolDefinition{{
				Name: "read", Description: "Read a file",
				Params: &core.FunctionParameters{Type: "object", Properties: core.Object{}, Required: required},
			}}))
			require.NoError(t, err)
			assert.Equal(t, "system", request.Table().Get(lug.String("system_prompt")).Str())
			tools := request.Table().Get(lug.String("tools")).Table()
			require.NotNil(t, tools)
			require.Equal(t, 1, tools.Len())
			tool := tools.Get(lug.Int(1)).Table()
			require.NotNil(t, tool)
			assert.Equal(t, "read", tool.Get(lug.String("name")).Str())
			assert.Equal(t, "Read a file", tool.Get(lug.String("description")).Str())
			params := tool.Get(lug.String("parameters")).Table()
			require.NotNil(t, params)
			assert.Equal(t, "object", params.Get(lug.String("type")).Str())
			got := params.Get(lug.String("required"))
			if len(required) == 0 {
				assert.True(t, got.IsNil())
				return
			}
			require.NotNil(t, got.Table())
			require.Equal(t, len(required), got.Table().Len())
			for i, name := range required {
				assert.Equal(t, name, got.Table().Get(lug.Int(int64(i+1))).Str())
			}
		})
	}
}

func TestBuildChatRequestFreshTables(t *testing.T) {
	message := core.Message{
		Role: core.RoleAssistant, Content: "working", ToolCallID: "call-1",
		ToolCalls: []core.ToolCall{{ID: "call-2", Function: core.Function{Name: "read", Arguments: "{}"}}},
		Images:    []core.Image{{Data: "aW1hZ2U=", MimeType: "image/png"}},
	}
	def := core.ToolDefinition{Name: "read", Params: &core.FunctionParameters{
		Type: "object", Properties: core.Object{"path": map[string]any{"type": "string"}},
		Required: []string{"path"},
	}}
	messages := []core.Message{message, message}
	tools := prepareChatTools([]core.ToolDefinition{def, def})
	first, err := buildChatRequest("system", messages, tools)
	require.NoError(t, err)
	second, err := buildChatRequest("system", messages, tools)
	require.NoError(t, err)
	assertFreshChatTables(t, first, second)
	for _, key := range []string{"messages", "tools"} {
		items := first.Table().Get(lug.String(key)).Table()
		assertFreshChatTables(t, items.Get(lug.Int(1)), items.Get(lug.Int(2)))
	}
}

func assertFreshChatTables(t *testing.T, first, second lug.Value) {
	t.Helper()
	if first.Table() == nil {
		assert.Equal(t, first, second)
		return
	}
	require.NotNil(t, second.Table())
	require.NotSame(t, first.Table(), second.Table())
	for key, value, ok := first.Table().Next(lug.Nil); ok; key, value, ok = first.Table().Next(key) {
		assertFreshChatTables(t, value, second.Table().Get(key))
	}
}

func BenchmarkBuildChatRequest(b *testing.B) {
	messages := make([]core.Message, 256)
	for i := range messages {
		role := core.RoleUser
		if i%2 != 0 {
			role = core.RoleAssistant
		}
		messages[i] = core.Message{Role: role, Content: strings.Repeat("Conversation history. ", 32)}
	}
	defs := make([]core.ToolDefinition, 16)
	for i := range defs {
		defs[i] = core.ToolDefinition{
			Name: fmt.Sprintf("tool_%d", i), Description: "Read project data using the supplied options.",
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"path": map[string]any{"type": "string"}, "query": map[string]any{"type": "string"},
					"limit": map[string]any{"type": "integer"}, "recursive": map[string]any{"type": "boolean"},
				},
				Required: []string{"path", "query", "limit", "recursive"},
			},
		}
	}
	for _, tc := range []struct {
		name     string
		messages []core.Message
		defs     []core.ToolDefinition
	}{
		{name: "long_history", messages: messages},
		{name: "tool_schemas", messages: messages[:2], defs: defs},
	} {
		b.Run(tc.name, func(b *testing.B) {
			tools := prepareChatTools(tc.defs)
			b.ReportAllocs()
			for b.Loop() {
				_, err := buildChatRequest("You are a coding assistant.", tc.messages, tools)
				if err != nil {
					require.NoError(b, err)
				}
			}
		})
	}
}
