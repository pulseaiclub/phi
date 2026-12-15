package agent

// Scratch profiling harness for sub-agent hot paths. Measures the local
// (non-LLM) cost of a simulated sub-agent job so optimizations target what
// actually burns CPU and allocations. Not a correctness suite; the tests in
// engine_test.go / engine_runner_test.go own behavior.

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/llm"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// scriptedTurn is one assistant turn: stream deltas, then either tool calls
// or the final text.
type scriptedTurn struct {
	deltas int      // 64-byte text deltas to stream before the final message
	text   string   // final text of the turn
	calls  []string // tool names to call; empty means final answer
}

// scriptedClient replays its turns in order, looping on the last one.
type scriptedClient struct {
	turns   []scriptedTurn
	current int
}

func (c *scriptedClient) Compact(_ context.Context, _ llm.CompactRequest) (llm.CompactResult, error) {
	return llm.CompactResult{Text: "summary"}, nil
}

func (c *scriptedClient) Stream(_ context.Context, _ []core.Message) iter.Seq2[core.StreamEvent, error] {
	turn := c.turns[min(c.current, len(c.turns)-1)]
	c.current++
	return func(yield func(core.StreamEvent, error) bool) {
		for range turn.deltas {
			if !yield(core.StreamEvent{
				Type:  core.StreamEventTypeDelta,
				Delta: core.StreamDelta{Content: strings.Repeat("d", 64)},
			}, nil) {
				return
			}
		}
		var calls []core.ToolCall
		for i, name := range turn.calls {
			calls = append(calls, core.ToolCall{
				Index:    i,
				ID:       "call_" + name + "_" + strconv.Itoa(i),
				Type:     "function",
				Function: core.Function{Name: name, Arguments: `{"path":"internal/agent/engine.go","query":"loop"}`},
			})
		}
		final := core.Message{
			Role:      core.RoleAssistant,
			Content:   turn.text,
			ToolCalls: calls,
			Usage:     core.Usage{PromptTokens: 12000, CompletionTokens: 800},
		}
		yield(core.StreamEvent{Type: core.StreamEventTypeDone, Final: &final}, nil)
	}
}

func scriptedTools() []tooldef.Tool {
	return []tooldef.Tool{
		{
			Definition: core.ToolDefinition{
				Name: "grep", Description: "grep", Readable: true,
				Params: &core.FunctionParameters{Type: "object"},
			},
			Run: func(_ context.Context, _ json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{
					Content: strings.Repeat("match line\n", 80),
					Detail:  "grep engine.go: 80 hits",
				}, nil
			},
		},
		{
			Definition: core.ToolDefinition{
				Name: "read", Description: "read", Readable: true,
				Params: &core.FunctionParameters{Type: "object"},
			},
			Run: func(_ context.Context, _ json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{Content: strings.Repeat("source line\n", 120), Detail: "read engine.go"}, nil
			},
		},
		{
			Definition: core.ToolDefinition{
				Name: "bash", Description: "bash",
				Params: &core.FunctionParameters{Type: "object"},
			},
			Run: func(_ context.Context, _ json.RawMessage) (tooldef.Result, error) {
				return tooldef.Result{Content: "ok", Detail: "go build ./..."}, nil
			},
		},
	}
}

// roundsWithTools builds turns: rounds tool rounds (2 read-only + 1 bash) then
// a final summary turn streaming a long reply.
func roundsWithTools(rounds, deltas int) []scriptedTurn {
	turns := make([]scriptedTurn, 0, rounds+1)
	for i := range rounds {
		turns = append(turns, scriptedTurn{
			deltas: 8,
			calls:  []string{"grep", "read", "bash"},
			text:   fmt.Sprintf("round %d: running recon tools", i),
		})
	}
	turns = append(turns, scriptedTurn{deltas: deltas, text: strings.Repeat("finding ", 400)})
	return turns
}

// runEngineCollect drives engine.Loop the way EngineRunner does and returns
// the last assistant text.
func runEngineCollect(ctx context.Context, eng *Engine, env job.RunEnv) (string, error) {
	var lastText string
	for ev, loopErr := range eng.Loop(ctx, env.Job.Prompt, LoopOpts{}) {
		if loopErr != nil {
			return lastText, loopErr
		}
		switch e := ev.(type) {
		case session.AssistantMessageUpdate:
			if e.Message.State == session.StateComplete {
				if t := strings.TrimSpace(e.Message.FlatText()); t != "" {
					lastText = t
				}
			}
		case session.ToolData:
			env.Log("tool " + e.Run.Name + " " + e.Run.Status.String())
		}
	}
	return lastText, nil
}

// BenchmarkSubagentJob measures one complete sub-agent job through the real
// Manager + scripted engine loop: spawn, tool rounds with streaming deltas, a
// long final summary, persisted child session, event log, result write. The
// scripted client stands in for the LLM so numbers isolate local machinery.
func BenchmarkSubagentJob(b *testing.B) {
	cfg := core.ModelConfig{Name: "fake"}
	for _, tc := range []struct {
		name        string
		rounds      int
		finalDeltas int
		persistSess bool
	}{
		{"rounds10_deltas8", 10, 8, true},
		{"rounds10_deltas200", 10, 200, true},
		{"rounds10_deltas200_nopersist", 10, 200, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			workDir := b.TempDir()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				client := &scriptedClient{turns: roundsWithTools(tc.rounds, tc.finalDeltas)}
				runner := job.RunnerFunc(func(ctx context.Context, env job.RunEnv) (string, error) {
					opts := []SessionOption{WithCwd(env.Job.WorkDir)}
					if tc.persistSess {
						opts = append(opts, WithSessionDir(filepath.Join(env.Job.Dir, "session")), WithPersist(true))
					}
					sess, err := NewSession(opts...)
					if err != nil {
						return "", err
					}
					exec := NewExecutor(tooldef.NewRegistry(scriptedTools()), env.Job.WorkDir, nil)
					eng, err := NewEngine(cfg, sess, client, exec)
					if err != nil {
						return "", err
					}
					return runEngineCollect(ctx, eng, env)
				})
				mgr, err := job.New(b.TempDir(), runner, job.WithRoleModels(map[job.Role]core.ModelConfig{
					job.RoleExplore: cfg,
				}))
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()

				info, err := mgr.Spawn(context.Background(), job.SpawnRequest{
					Prompt:  "recon the engine",
					Role:    job.RoleExplore,
					WorkDir: workDir,
				})
				if err != nil {
					b.Fatal(err)
				}
				if _, err := mgr.Wait(context.Background(), info.ID); err != nil {
					b.Fatal(err)
				}

				b.StopTimer()
				_ = mgr.Close(context.Background())
			}
		})
	}
}

// BenchmarkChildStartup measures engine assembly only: role spec, session
// creation, prompt build, client + executor construction — the fixed cost
// every spawn pays before the first token.
func BenchmarkChildStartup(b *testing.B) {
	cfg := core.ModelConfig{Name: "fake"}
	dir := b.TempDir()
	b.ResetTimer()
	for b.Loop() {
		sess, err := NewSession(WithCwd(dir))
		if err != nil {
			b.Fatal(err)
		}
		spec := SpecForRole(job.RoleExplore)
		exec := NewExecutor(tooldef.NewRegistry(spec.Tools), dir, nil)
		if _, err := NewEngine(cfg, sess, &scriptedClient{}, exec); err != nil {
			b.Fatal(err)
		}
	}
}
