package openai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/llm"
	"github.com/pulseaiclub/phi/internal/util"
)

var benchSink int

func benchConversation(turns, toolResultBytes int) []core.Message {
	result := strings.Repeat("line of tool output\n", toolResultBytes/21+1)
	msgs := make([]core.Message, 0, turns*5)
	for i := range turns {
		msgs = append(msgs,
			core.Message{Role: core.RoleUser, Content: fmt.Sprintf("please look at item %d", i)},
			core.Message{Role: core.RoleAssistant, ToolCalls: []core.ToolCall{
				{
					Index:    0,
					ID:       fmt.Sprintf("call_%02d_a", i),
					Type:     "function",
					Function: core.Function{Name: "read", Arguments: `{"path":"internal/llm/client/client.go"}`},
				},
				{
					Index:    1,
					ID:       fmt.Sprintf("call_%02d_b", i),
					Type:     "function",
					Function: core.Function{Name: "grep", Arguments: `{"pattern":"BuildRequest"}`},
				},
			}},
			core.Message{Role: core.RoleTool, ToolCallID: fmt.Sprintf("call_%02d_a", i), Content: result},
			core.Message{Role: core.RoleTool, ToolCallID: fmt.Sprintf("call_%02d_b", i), Content: result},
			core.Message{Role: core.RoleAssistant, Content: fmt.Sprintf("item %d is fine", i)},
		)
	}
	return msgs
}

func benchTools() []core.ToolDefinition {
	const n = 20
	tools := make([]core.ToolDefinition, 0, n)
	for i := range n {
		tools = append(tools, core.ToolDefinition{
			Name:        fmt.Sprintf("tool_%02d", i),
			Description: strings.Repeat("does a thing. ", 20),
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"path":    core.Object{"type": "string", "description": "the path"},
					"pattern": core.Object{"type": "string", "description": "the pattern"},
					"limit":   core.Object{"type": "integer"},
				},
				Required: []string{"path"},
			},
		})
	}
	return tools
}

func BenchmarkBuildRequest(b *testing.B) {
	tools := benchTools()
	benchmarkBuildRequest(b, func(cfg core.ModelConfig, system string, msgs []core.Message) *Request {
		return BuildRequest(cfg, system, msgs, tools)
	})
}

func BenchmarkBuildPreparedRequest(b *testing.B) {
	tools := llm.PrepareTools(benchTools())
	benchmarkBuildRequest(b, func(cfg core.ModelConfig, system string, msgs []core.Message) *Request {
		return BuildPreparedRequest(cfg, system, msgs, tools)
	})
}

func BenchmarkToolSchemaRequest(b *testing.B) {
	defs := benchTools()
	prepared := llm.PrepareTools(defs)
	cfg := core.ModelConfig{Name: "gpt-4o"}
	messages := []core.Message{{Role: core.RoleUser, Content: "Read the file."}}
	for _, tc := range []struct {
		name  string
		build func() *Request
	}{
		{"one_shot", func() *Request { return BuildRequest(cfg, "", messages, defs) }},
		{"prepared", func() *Request { return BuildPreparedRequest(cfg, "", messages, prepared) }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				body, err := json.Marshal(tc.build())
				if err != nil {
					b.Fatal(err)
				}
				benchSink = len(body)
			}
		})
	}
}

func benchmarkBuildRequest(b *testing.B, build func(core.ModelConfig, string, []core.Message) *Request) {
	cfg := core.ModelConfig{Name: "gpt-4o", APIKey: "k", BaseURL: "https://api.openai.com/v1"}
	system := strings.Repeat("You are a coding agent working in a Go repo.\n", 100)
	msgs := benchConversation(20, 16*1024)

	b.ReportAllocs()
	for b.Loop() {
		req := build(cfg, system, msgs)
		body, err := json.Marshal(req)
		if err != nil {
			b.Fatal(err)
		}
		benchSink = len(body)
	}
}

// benchStream builds an OpenAI SSE body of n content deltas.
func benchStream(n int) []byte {
	var sb strings.Builder
	sb.WriteString(`data: {"choices":[{"delta":{"role":"assistant","content":""}}]}`)
	sb.WriteString("\n\n")
	for i := range n {
		fmt.Fprintf(&sb,
			"data: {\"choices\":[{\"delta\":{\"content\":\"chunk-%04d \"}}]}\n\n",
			i)
	}
	sb.WriteString(`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`)
	sb.WriteString("\n\n")
	sb.WriteString("data: [DONE]\n\n")
	return []byte(sb.String())
}

// BenchmarkStreamLocal times one whole client-side turn against a loopback
// server, i.e. everything the client does except the internet: build the body,
// marshal it, POST it, and parse the stream back.
func BenchmarkStreamLocal(b *testing.B) {
	cfg := core.ModelConfig{Name: "gpt-4o", APIKey: "k"}
	system := strings.Repeat("You are a coding agent working in a Go repo.\n", 100)
	tools := benchTools()
	msgs := benchConversation(20, 16*1024)
	body := benchStream(4000)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", util.ContentEventStream)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	cfg.BaseURL = srv.URL

	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		req := BuildRequest(cfg, system, msgs, tools)
		for ev, err := range StreamChatCompletion(b.Context(), srv.Client(), cfg, req) {
			if err != nil {
				b.Fatal(err)
			}
			benchSink += len(ev.Delta.Content)
		}
	}
}
