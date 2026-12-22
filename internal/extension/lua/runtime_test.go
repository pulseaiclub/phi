package lua

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

func extensionSource(t *testing.T, source string) loader.Extension {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.lua"), []byte(source), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "phi.yaml"), []byte("name: test\nentry: index.lua\n"), 0o600))
	return loader.Extension{Path: dir, Manifest: loader.Manifest{Name: "test", Entry: "index.lua"}}
}

func TestLuaModelStream(t *testing.T) {
	discovered := extensionSource(t, `
		phi.register_model{
			name = "echo",
			context_window = 1000,
			think_enabled = true,
			stream = function(request, emit)
				emit{reasoning = "think"}
				emit{
					content = request.messages[1].content .. "!",
					usage = {total_tokens = 3},
				}
			end,
		}
	`)
	runtime, err := Start(t.Context(), discovered)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)
	models := runtime.Models()
	require.Len(t, models, 1)
	assert.Equal(t, ext.ConnExt, models[0].Conn)
	assert.Equal(t, 1000, models[0].ContextWindow)

	messages, _ := json.Marshal([]map[string]string{{"role": "user", "content": "hello"}})
	var events []ext.ModelStreamEvent
	for event, err := range runtime.StreamModel(t.Context(), ext.ModelInvoke{Model: "echo", MessagesJSON: messages}) {
		require.NoError(t, err)
		events = append(events, event)
	}
	require.Len(t, events, 3)
	assert.Equal(t, "think", events[0].Reasoning)
	assert.Equal(t, "hello!", events[1].Content)
	assert.JSONEq(t, `{"total_tokens":3}`, string(events[1].UsageJSON))
	assert.Equal(t, "done", events[2].Type)
}

func TestSSEModelStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "Bearer token", req.Header.Get("Authorization"))
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		assert.Equal(t, "hello", body["prompt"])
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprint(w, "event: delta\ndata: {\"content\":\"hel\"}\n\ndata: {\"content\":\"lo\"}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	discovered := extensionSource(t, fmt.Sprintf(`
		phi.register_model{
			name = "proxy",
			stream = function(request, emit)
				phi.sse({
					url = %q,
					headers = {Authorization = "Bearer token"},
					body = {prompt = request.messages[1].content},
				}, function(event)
					if event.data == "[DONE]" then return end
					emit(phi.json_decode(event.data))
				end)
			end,
		}
	`, server.URL))
	runtime, err := Start(t.Context(), discovered)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)
	messages, _ := json.Marshal([]map[string]string{{"content": "hello"}})
	var content string
	for event, err := range runtime.StreamModel(t.Context(), ext.ModelInvoke{Model: "proxy", MessagesJSON: messages}) {
		require.NoError(t, err)
		content += event.Content
	}
	assert.Equal(t, "hello", content)
}

func TestSSECancellationAbortsRequest(t *testing.T) {
	requestDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"content\":\"start\"}\n\n")
		flusher.Flush()
		<-req.Context().Done()
		close(requestDone)
	}))
	t.Cleanup(server.Close)
	discovered := extensionSource(t, fmt.Sprintf(`
		phi.register_model{
			name = "proxy",
			stream = function(request, emit)
				phi.sse({url = %q}, function(event)
					emit(phi.json_decode(event.data))
				end)
			end,
		}
	`, server.URL))
	runtime, err := Start(t.Context(), discovered)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)
	ctx, cancel := context.WithCancel(t.Context())
	stream := runtime.StreamModel(ctx, ext.ModelInvoke{Model: "proxy"})
	stream(func(event ext.ModelStreamEvent, err error) bool {
		if err != nil {
			assert.ErrorIs(t, err, context.Canceled)
			return false
		}
		if event.Content == "start" {
			cancel()
		}
		return true
	})
	select {
	case <-requestDone:
	case <-time.After(time.Second):
		require.Fail(t, "upstream request was not cancelled")
	}
}

func TestConsumerCanStopAfterFirstDelta(t *testing.T) {
	discovered := extensionSource(t, `
		phi.register_model{
			name = "echo",
			stream = function(request, emit)
				emit{content = "first"}
				emit{content = "late"}
			end,
		}
	`)
	runtime, err := Start(t.Context(), discovered)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)
	require.NotPanics(t, func() {
		for event, err := range runtime.StreamModel(t.Context(), ext.ModelInvoke{Model: "echo"}) {
			require.NoError(t, err)
			assert.Equal(t, "first", event.Content)
			break
		}
	})
}

func TestCancellationDoesNotPoisonNextStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-req.Context().Done()
	}))
	t.Cleanup(server.Close)
	discovered := extensionSource(t, fmt.Sprintf(`
		phi.register_model{
			name = "slow",
			stream = function(request, emit)
				phi.sse({url = %q}, function(event) end)
			end,
		}
		phi.register_model{
			name = "fast",
			stream = function(request, emit)
				emit{content = "ok"}
			end,
		}
	`, server.URL))
	runtime, err := Start(t.Context(), discovered)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	for _, err := range runtime.StreamModel(ctx, ext.ModelInvoke{Model: "slow"}) {
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	}
	var content string
	for event, err := range runtime.StreamModel(t.Context(), ext.ModelInvoke{Model: "fast"}) {
		require.NoError(t, err)
		content += event.Content
	}
	assert.Equal(t, "ok", content)
}

func TestConcurrentExtensionsHaveIndependentCancellation(t *testing.T) {
	slowStarted := make(chan struct{})
	fastStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Query().Get("model") == "slow" {
			close(slowStarted)
		} else {
			close(fastStarted)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"content\":\"start\"}\n\n")
		flusher.Flush()
		<-req.Context().Done()
	}))
	t.Cleanup(server.Close)
	source := func(model string) string {
		return fmt.Sprintf(`
			phi.register_model{
				name = %q,
				stream = function(request, emit)
					phi.sse({url = %q .. "?model=" .. request.model}, function(event)
						emit(phi.json_decode(event.data))
					end)
				end,
			}
		`, model, server.URL)
	}
	fastRuntime, err := Start(t.Context(), extensionSource(t, source("fast")))
	require.NoError(t, err)
	t.Cleanup(fastRuntime.Close)
	slowRuntime, err := Start(t.Context(), extensionSource(t, source("slow")))
	require.NoError(t, err)
	t.Cleanup(slowRuntime.Close)

	fastCtx, fastCancel := context.WithCancel(t.Context())
	fastDone := make(chan struct{})
	go func() {
		defer close(fastDone)
		for _, err := range fastRuntime.StreamModel(fastCtx, ext.ModelInvoke{Model: "fast"}) {
			_ = err
		}
	}()
	select {
	case <-fastStarted:
	case <-time.After(time.Second):
		require.Fail(t, "fast request did not start")
	}
	slowCtx, slowCancel := context.WithTimeout(t.Context(), time.Second)
	defer slowCancel()
	slowDone := make(chan error, 1)
	go func() {
		for _, err := range slowRuntime.StreamModel(slowCtx, ext.ModelInvoke{Model: "slow"}) {
			if err != nil {
				slowDone <- err
				return
			}
		}
		slowDone <- nil
	}()
	select {
	case <-slowStarted:
	case <-time.After(time.Second):
		require.Fail(t, "slow request did not start")
	}
	fastCancel()
	<-fastDone
	select {
	case err := <-slowDone:
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		require.Fail(t, "slow stream did not finish independently")
	}
}

func TestCloseAbortsActiveStream(t *testing.T) {
	requestStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"content\":\"start\"}\n\n")
		w.(http.Flusher).Flush()
		close(requestStarted)
		<-req.Context().Done()
	}))
	t.Cleanup(server.Close)
	discovered := extensionSource(t, fmt.Sprintf(`
		phi.register_model{
			name = "proxy",
			stream = function(request, emit)
				phi.sse({url = %q}, function(event)
					emit(phi.json_decode(event.data))
				end)
			end,
		}
	`, server.URL))
	runtime, err := Start(t.Context(), discovered)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		var got error
		for _, err := range runtime.StreamModel(t.Context(), ext.ModelInvoke{Model: "proxy"}) {
			if err != nil {
				got = err
			}
		}
		done <- got
	}()
	select {
	case <-requestStarted:
	case <-time.After(time.Second):
		require.Fail(t, "request did not start")
	}
	runtime.Close()
	select {
	case err := <-done:
		require.ErrorContains(t, err, "closed")
	case <-time.After(time.Second):
		require.Fail(t, "Close did not abort the stream")
	}
	assert.True(t, runtime.Closed())
}

func TestModelRegistrationErrors(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "missing name",
			source: `phi.register_model{stream = function() end}`,
			want:   "model name is required",
		},
		{
			name:   "bad conn",
			source: `phi.register_model{name = "x", conn = "direct"}`,
			want:   "conn must be empty or",
		},
		{
			name:   "ext without stream",
			source: `phi.register_model{name = "x", conn = "ext"}`,
			want:   "stream function is required",
		},
		{
			name: "duplicate",
			source: `
				phi.register_model{name = "x"}
				phi.register_model{name = "x"}
			`,
			want: "already registered",
		},
		{
			name:   "stream not a function",
			source: `phi.register_model{name = "x", stream = "fast"}`,
			want:   "stream must be a function",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Start(t.Context(), extensionSource(t, tc.source))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRejectsEscapingEntry(t *testing.T) {
	dir := t.TempDir()
	discovered := loader.Extension{Path: dir, Manifest: loader.Manifest{Name: "escape", Entry: "../index.lua"}}
	_, err := Start(t.Context(), discovered)
	require.ErrorContains(t, err, "escapes the extension directory")
}
