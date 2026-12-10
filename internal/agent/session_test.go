package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/core"

	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/session"
)

func TestSessionPersistFlush(t *testing.T) {
	dir := t.TempDir()
	sess, err := NewSession(
		WithCwd(dir),
		WithSessionDir(dir),
		WithPersist(true),
	)
	require.NoError(t, err)
	assert.NotEmpty(t, sess.ID())
	assert.NotEmpty(t, sess.File())

	require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "hi"}))
	_, err = os.Stat(sess.File())
	assert.True(t, os.IsNotExist(err), "should not flush before first assistant")

	require.NoError(t, sess.Append(core.Message{Role: core.RoleAssistant, Content: "hello"}))
	require.FileExists(t, sess.File())

	b, err := os.ReadFile(sess.File())
	require.NoError(t, err)
	var header struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	first := splitFirstJSONL(b)
	require.NoError(t, json.Unmarshal(first, &header))
	assert.Equal(t, "EntrySession", header.Type)
	assert.Equal(t, sess.ID(), header.ID)
}

func TestSessionPersistFalseNoDisk(t *testing.T) {
	sess, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	assert.Empty(t, sess.File())
	require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "a"}))
	require.NoError(t, sess.Append(core.Message{Role: core.RoleAssistant, Content: "b"}))
	assert.Empty(t, sess.File())
}

func TestSessionBuildContextLabelsCompactionSummary(t *testing.T) {
	dir := t.TempDir()
	sess, err := NewSession(WithCwd(dir), WithSessionDir(dir))
	require.NoError(t, err)

	require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "first"}))
	require.NoError(t, sess.Append(core.Message{Role: core.RoleAssistant, Content: "answer"}))
	_, err = sess.AppendCompaction(session.Compaction{Summary: "we renamed the SDK"})
	require.NoError(t, err)
	require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "carry on"}))

	msgs := sess.BuildContext()
	require.Len(t, msgs, 2)
	assert.Equal(t, core.RoleUser, msgs[0].Role)
	assert.Equal(
		t,
		"The conversation history before this point was compacted into the following summary:\n\n<summary>\nwe renamed the SDK\n</summary>",
		msgs[0].Content,
	)
	assert.Equal(t, "carry on", msgs[1].Content)

	// The entry keeps the raw summary: the next round feeds it back to the
	// summarizer as PreviousSummary, which must not see the label.
	found := false
	for _, entry := range sess.PathEntries() {
		if ce, ok := entry.(session.CompactionEntry); ok {
			assert.Equal(t, "we renamed the SDK", ce.Compaction.Summary)
			found = true
		}
	}
	assert.True(t, found, "compaction entry missing from the path")
}

func splitFirstJSONL(b []byte) []byte {
	for i, c := range b {
		if c == '\n' {
			return b[:i]
		}
	}
	return b
}

func TestSessionModelSelectionAdvancesCursor(t *testing.T) {
	sess, err := NewSession(WithModel("initial"))
	require.NoError(t, err)
	assert.Equal(t, "initial", sess.ModelName())
	require.NotEmpty(t, sess.LastID(), "the initial model is a session entry")
	require.NoError(t, sess.AddUser("hello"))
	before := sess.LastID()
	context := sess.BuildContext()
	require.NoError(t, sess.SetModel("next"))
	assert.NotEqual(t, before, sess.LastID(), "compaction must detect model changes while summarizing")
	assert.Equal(t, sess.manager.LeafID(), sess.LastID())
	assert.Equal(t, context, sess.BuildContext(), "model selection must not add an LLM message")
	leaf, count := sess.LastID(), sess.Len()
	require.NoError(t, sess.SetModel("next"))
	assert.Equal(t, leaf, sess.LastID())
	assert.Equal(t, count, sess.Len())
	require.NoError(t, sess.AddUser("continue"))
	assert.Equal(t, "next", sess.ModelName())
	require.Len(t, sess.BuildContext(), 2)
}

func TestSessionAnthropicContinuation(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"opaque+=="}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"encrypted+=="}}`,
		`data: {"type":"content_block_stop","index":1}`,
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"text","text":"checking"}}`,
		`data: {"type":"content_block_stop","index":2}`,
		`data: {"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"toolu.original","name":"read","input":{}}}`,
		`data: {"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a.go\"}"}}`,
		`data: {"type":"content_block_stop","index":3}`,
		`data: {"type":"message_stop"}`,
	}, "\n\n") + "\n\n"
	requests := make(chan []byte, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer server.Close()
	cfg := core.ModelConfig{
		Name: "claude", API: core.Anthropic, APIKey: "test", BaseURL: server.URL,
		Think: core.ThinkConfig{Enabled: true},
	}
	client := llmclient.NewClient(cfg, llmclient.Hooks{}, nil, "system")
	dir := t.TempDir()
	sess, err := NewSession(WithCwd(dir), WithSessionDir(dir), WithPersist(true))
	require.NoError(t, err)
	require.NoError(t, sess.Append(core.Message{Role: core.RoleUser, Content: "read a.go"}))
	var final *core.Message
	for ev, streamErr := range client.Stream(t.Context(), sess.BuildContext()) {
		require.NoError(t, streamErr)
		if ev.Final != nil {
			final = ev.Final
		}
	}
	<-requests
	require.NotNil(t, final)
	require.NotNil(t, final.ProviderState)
	require.Len(t, final.ProviderState.Data.Items, 4)
	require.NoError(t, sess.Append(*final))
	resumed, err := NewSession(WithResumePath(sess.File()))
	require.NoError(t, err)
	history := resumed.BuildContext()
	require.Len(t, history, 2)
	assert.Equal(t, final.ProviderState, history[1].ProviderState)
	assert.Equal(t, final.Content, history[1].Content)
	assert.Equal(t, final.ToolCalls, history[1].ToolCalls)
	require.NoError(t, resumed.Append(core.Message{
		Role: core.RoleTool, ToolCallID: final.ToolCalls[0].ID, Content: "package main",
	}))
	for _, streamErr := range client.Stream(t.Context(), resumed.BuildContext()) {
		require.NoError(t, streamErr)
	}
	var wire struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	body := <-requests
	require.NoError(t, json.Unmarshal(body, &wire))
	require.Len(t, wire.Messages, 3)
	var items []json.RawMessage
	require.NoError(t, json.Unmarshal(wire.Messages[1].Content, &items))
	require.Len(t, items, 4)
	for i, item := range final.ProviderState.Data.Items {
		assert.JSONEq(t, string(item), string(items[i]))
	}
	assert.Equal(t, "assistant", wire.Messages[1].Role)
	assert.JSONEq(
		t,
		`[{"type":"tool_result","tool_use_id":"toolu.original","content":"package main","cache_control":{"type":"ephemeral","ttl":"1h"}}]`,
		string(wire.Messages[2].Content),
	)
}

func TestSessionNativeCompaction(t *testing.T) {
	dir := t.TempDir()
	sess, err := NewSession(WithCwd(dir), WithSessionDir(dir), WithPersist(true))
	require.NoError(t, err)
	require.NoError(t, sess.AddUser("old"))
	state := &core.ProviderState{Provider: core.ProviderAnthropic, Data: core.ProviderData{Items: []json.RawMessage{
		json.RawMessage(`{"type":"thinking","thinking":"","signature":"signed"}`),
	}}}
	require.NoError(t, sess.Append(core.Message{Role: core.RoleAssistant, ProviderState: state}))
	keep := sess.LastID()
	require.NoError(t, sess.SetModel("before-compaction"))
	_, err = sess.AppendCompaction(session.Compaction{
		Summary: "summary", FirstKeptEntryID: keep,
	})
	require.NoError(t, err)
	require.NoError(t, sess.SetModel("after-compaction"))
	require.NoError(t, sess.Append(core.Message{Role: core.RoleAssistant, ProviderState: state}))
	resumed, err := NewSession(WithResumePath(sess.File()))
	require.NoError(t, err)
	for _, current := range []*Session{sess, resumed} {
		messages := current.BuildContext()
		require.Len(t, messages, 3)
		assert.Contains(t, messages[0].Content, "summary")
		assert.Nil(t, messages[1].ProviderState, "retained provider state belongs to the replaced prefix")
		assert.Equal(t, state, messages[2].ProviderState, "new responses belong to the summary prefix")
		assert.Equal(t, messages, current.BuildContext(), "cached projection must agree")
		entries := current.PathEntries()
		assert.Equal(t, state, entries[1].(session.SessionMessageEntry).Message.ProviderState,
			"projection must leave persisted history intact")
	}
}
