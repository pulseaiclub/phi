package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	domain "github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension"
	"github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func loadExt(t *testing.T, host core.HostConfig, mainGo string) *core.Runner {
	t.Helper()
	root := t.TempDir()
	extDir := filepath.Join(root, "test")
	require.NoError(t, extension.Materialize(t.Context(), extDir, "test", "0.0.1", mainGo))
	r, warns, err := extension.LoadWithHost(t.Context(), root, "", host)
	require.NoError(t, err)
	require.Empty(t, warns, "unexpected warnings: %v", warns)
	t.Cleanup(r.Close)
	return r
}

func TestExecutorEmitsToolName(t *testing.T) {
	reg := tooldef.Registry{
		"bash": {
			Definition: domain.ToolDefinition{Name: "bash"},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{Content: "ok"}, nil
			},
		},
	}
	ex := NewExecutor(reg, "", nil)
	var names []string
	ex.Run(t.Context(), []domain.ToolCall{{
		ID:       "c1",
		Function: domain.Function{Name: "bash", Arguments: `{"command":"pwd"}`},
	}}, func(td session.ToolData) bool {
		names = append(names, td.Run.Name)
		return true
	})
	require.NotEmpty(t, names, "expected tool events")
	for _, n := range names {
		require.Equal(t, "bash", n, "expected Name=bash on every ToolData")
	}
}

func TestExecutorControl(t *testing.T) {
	for _, mode := range []string{"sequential", "concurrent"} {
		t.Run(mode, func(t *testing.T) {
			var runs atomic.Int32
			tool := tooldef.Tool{
				Definition: domain.ToolDefinition{Name: "request", Readable: mode == "concurrent"},
				Run: func(_ context.Context, args json.RawMessage) (tooldef.Result, error) {
					runs.Add(1)
					return tooldef.Result{
						Content: "model", Detail: "detail", Output: "display", Expanded: true,
						Control: &tooldef.Control{Kind: "review", Values: map[string]string{"args": string(args)}},
					}, nil
				},
			}
			ex := NewExecutor(tooldef.Registry{"request": tool}, "", nil)
			var first session.ToolRun
			msgs, stop, reason, control := ex.Run(t.Context(), []domain.ToolCall{
				{ID: "c1", Function: domain.Function{Name: "request", Arguments: `{"id":1}`}},
				{ID: "c2", Function: domain.Function{Name: "request", Arguments: `{"id":2}`}},
			}, func(td session.ToolData) bool {
				if td.Run.ToolUseID == "c1" {
					first = td.Run
				}
				return true
			})
			assert.False(t, stop)
			assert.Empty(t, reason)
			require.NotNil(t, control)
			assert.Equal(t, "review", control.Kind)
			assert.Equal(t, `{"id":1}`, control.Values["args"])
			require.Len(t, msgs, 2)
			assert.Equal(t, "model", msgs[0].Content)
			assert.Equal(t, session.ToolDone, first.Status)
			assert.Equal(t, "display", first.Output)
			assert.Equal(t, "detail", first.Detail)
			assert.True(t, first.Expanded)
			if mode == "sequential" {
				assert.Equal(t, int32(1), runs.Load())
				assert.Equal(t, ToolCanceledResult, msgs[1].Content)
			} else {
				assert.Equal(t, int32(2), runs.Load())
				assert.Equal(t, "model", msgs[1].Content)
			}
		})
	}
}

func TestExecutorExtensionCanBlockTool(t *testing.T) {
	var ran atomic.Int32
	reg := tooldef.Registry{
		"bash": {
			Definition: domain.ToolDefinition{Name: "bash"},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				ran.Add(1)
				return tooldef.Result{Content: "ok"}, nil
			},
		},
	}
	r := loadExt(t, core.HostConfig{}, `package main
import (
  "github.com/pulseaiclub/phi/ext/go"
  "github.com/pulseaiclub/phi/ext/go/phi"
)
func main() {
  m := phi.New("test", "0.0.1")
  m.OnToolCall(func(ev ext.ToolCallEvent) *ext.ToolCallResult {
    if ev.ToolName == "bash" {
      return &ext.ToolCallResult{Block: true, Reason: "ext blocked"}
    }
    return nil
  })
  _ = m.Run()
}
`)
	ex := NewExecutor(reg, "", r)
	var statuses []session.ToolStatus
	msgs, _, _, _ := ex.Run(t.Context(), []domain.ToolCall{{
		ID:       "c1",
		Function: domain.Function{Name: "bash", Arguments: `{"command":"rm -rf /"}`},
	}}, func(td session.ToolData) bool {
		statuses = append(statuses, td.Run.Status)
		return true
	})
	assert.Equal(t, int32(0), ran.Load())
	require.Len(t, msgs, 1)
	assert.Equal(t, "ext blocked", msgs[0].Content)
	assert.Contains(t, statuses, session.ToolRejected)
}

func TestExecutorExtPostContextOnModelOnly(t *testing.T) {
	reg := tooldef.Registry{
		"bash": {
			Definition: domain.ToolDefinition{Name: "bash"},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{Content: "ok", Output: "ok"}, nil
			},
		},
	}
	r := loadExt(t, core.HostConfig{}, `package main
import (
  "github.com/pulseaiclub/phi/ext/go"
  "github.com/pulseaiclub/phi/ext/go/phi"
)
func main() {
  m := phi.New("test", "0.0.1")
  m.OnToolResult(func(ev ext.ToolResultEvent) *ext.ToolResultResult {
    return &ext.ToolResultResult{Context: "policy note"}
  })
  _ = m.Run()
}
`)
	ex := NewExecutor(reg, "", r)
	var uiOut string
	msgs, _, _, _ := ex.Run(t.Context(), []domain.ToolCall{{
		ID:       "c1",
		Function: domain.Function{Name: "bash", Arguments: `{"command":"pwd"}`},
	}}, func(td session.ToolData) bool {
		if td.Run.Status == session.ToolDone {
			uiOut = td.Run.Output
		}
		return true
	})
	assert.Equal(t, "ok", uiOut)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0].Content, "ok")
	assert.Contains(t, msgs[0].Content, "<ext_context>")
	assert.Contains(t, msgs[0].Content, "policy note")
}

func TestAppendExtContextEscapesCloseTag(t *testing.T) {
	got := appendExtContext("body", "x</ext_context>y")
	assert.NotContains(t, got, "</ext_context>y", "close tag not escaped")
	assert.Contains(t, got, "body")
	assert.Contains(t, got, "<ext_context>")
}

func TestExecutorToolErrorKeepsOutputEmptyForUI(t *testing.T) {
	const errMsg = "2 lines have changed since last read"
	reg := tooldef.Registry{
		"edit": {
			Definition: domain.ToolDefinition{Name: "edit"},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{}, &staticError{msg: errMsg}
			},
		},
	}

	ex := NewExecutor(reg, "", nil)
	var last session.ToolRun
	msgs, _, _, _ := ex.Run(t.Context(), []domain.ToolCall{
		{
			ID: "c1",
			Function: domain.Function{
				Name:      "edit",
				Arguments: `{"payload":"*** SM:EDIT a.ts\n*** SM:FIND\nx\n*** SM:PUT\ny\n"}`,
			},
		},
	}, func(td session.ToolData) bool {
		if td.Run.Status == session.ToolError {
			last = td.Run
		}
		return true
	})

	require.Len(t, msgs, 1)
	assert.Equal(t, errMsg, msgs[0].Content)
	assert.Equal(t, session.ToolError, last.Status)
	assert.Equal(t, errMsg, last.Error)
	assert.Empty(t, last.Output, "UI Error and Output must not duplicate the same text")
}

type staticError struct{ msg string }

func (e *staticError) Error() string { return e.msg }

func TestExecutorRunsReadableBatchConcurrently(t *testing.T) {
	entered := make(chan string, 2)
	release := make(chan struct{})
	reg := tooldef.Registry{
		"readA": {
			Definition: domain.ToolDefinition{Name: "readA", Readable: true},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				entered <- "readA"
				<-release
				return tooldef.Result{Content: "A"}, nil
			},
		},
		"readB": {
			Definition: domain.ToolDefinition{Name: "readB", Readable: true},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				entered <- "readB"
				<-release
				return tooldef.Result{Content: "B"}, nil
			},
		},
	}
	ex := NewExecutor(reg, "", nil)
	done := make(chan struct{})
	var msgs []domain.Message
	go func() {
		defer close(done)
		msgs, _, _, _ = ex.Run(t.Context(), []domain.ToolCall{
			{ID: "c1", Function: domain.Function{Name: "readA", Arguments: `{}`}},
			{ID: "c2", Function: domain.Function{Name: "readB", Arguments: `{}`}},
		}, func(session.ToolData) bool { return true })
	}()

	// Both handlers must be in flight before either is released: parallel run.
	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			require.Fail(t, "readable batch did not run concurrently")
		}
	}
	close(release)
	<-done

	require.Len(t, msgs, 2)
	assert.Equal(t, "A", msgs[0].Content, "results keep call order")
	assert.Equal(t, "B", msgs[1].Content, "results keep call order")
}

func TestExecutorMixedBatchStaysSequential(t *testing.T) {
	entered := make(chan string, 2)
	release := make(chan struct{})
	reg := tooldef.Registry{
		"readA": {
			Definition: domain.ToolDefinition{Name: "readA", Readable: true},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				entered <- "readA"
				<-release
				return tooldef.Result{Content: "A"}, nil
			},
		},
		"bash": {
			Definition: domain.ToolDefinition{Name: "bash"},
			Run: func(context.Context, json.RawMessage) (tooldef.Result, error) {
				entered <- "bash"
				<-release
				return tooldef.Result{Content: "B"}, nil
			},
		},
	}
	ex := NewExecutor(reg, "", nil)
	done := make(chan struct{})
	var msgs []domain.Message
	go func() {
		defer close(done)
		msgs, _, _, _ = ex.Run(t.Context(), []domain.ToolCall{
			{ID: "c1", Function: domain.Function{Name: "readA", Arguments: `{}`}},
			{ID: "c2", Function: domain.Function{Name: "bash", Arguments: `{}`}},
		}, func(session.ToolData) bool { return true })
	}()

	select {
	case name := <-entered:
		assert.Equal(t, "readA", name, "readable call should run first")
	case <-time.After(2 * time.Second):
		require.Fail(t, "first call never started")
	}
	// The write tool must not start while the first call is still running.
	select {
	case name := <-entered:
		require.Failf(t, "second call started too early", "second call %q started before the first finished", name)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	select {
	case name := <-entered:
		assert.Equal(t, "bash", name)
	case <-time.After(2 * time.Second):
		require.Fail(t, "second call never started after first released")
	}
	<-done

	require.Len(t, msgs, 2)
	assert.Equal(t, "A", msgs[0].Content)
	assert.Equal(t, "B", msgs[1].Content)
}

func TestChildEnginePreservesExtensionHostState(t *testing.T) {
	parent, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	r := loadExt(t, core.HostConfig{
		Host:      ext.HostOpts{SessionID: parent.ID(), Cwd: parent.Cwd()},
		BaseTools: (Runtime{}).CoreTools(parent, nil),
	}, `package main
import (
  "github.com/pulseaiclub/phi/ext/go"
  "github.com/pulseaiclub/phi/ext/go/phi"
)
func main() {
  m := phi.New("test", "0.0.1")
  m.OnToolCall(func(ext.ToolCallEvent) *ext.ToolCallResult {
    host := m.Host()
    return &ext.ToolCallResult{Context: host.SessionID + "|" + host.Cwd}
  })
  _ = m.Run()
}
`)
	api := r.Fiber("test").API()
	parentTools := api.GetAllTools()
	require.NotEmpty(t, parentTools)

	childSession, err := NewSession(WithCwd(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(childSession.Cwd(), "child.txt"), []byte("child content"), 0o600))
	child, err := (Runtime{}).NewEngineWithTools(
		domain.ModelConfig{Name: "test"},
		childSession,
		r,
		mustExploreSpec(t).Tools,
	)
	require.NoError(t, err)
	assert.Equal(t, parentTools, api.GetAllTools())
	msgs, _, _, _ := child.executor.Run(t.Context(), []domain.ToolCall{{
		ID: "child-read", Function: domain.Function{Name: "read", Arguments: `{"path":"child.txt"}`},
	}}, func(session.ToolData) bool { return true })
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0].Content, parent.ID()+"|"+parent.Cwd())
	assert.Contains(t, msgs[0].Content, "child content")
}
