package agenttool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/specialist"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/util"
)

// defaultSpecialist is the manifest name used when agent_spawn omits one.
const defaultSpecialist = "explore"

const agentLaunchGuidance = `Launch a sub-agent running as a specialist. Specialists are markdown manifests
(name, description, optional model, tool set, instructions); built-ins ship with
phi and users/projects can add more under ~/.phi/specialists and .phi/specialists.

When NOT to use any sub-agent:
- Exact file path already known — use read yourself
- Exact symbol like "class Foo" — use grep yourself
- Tiny local edit — edit/write yourself

How to use:
1. Spawn jobs first, do any independent work, then use agent_wait with only job_id when you need a result. It wakes on completion; do not guess a timeout or poll. For parallel jobs, spawn all first, then wait each.
2. Stateless: put a highly detailed, self-contained prompt and say what the final summary must include.
3. You only receive the final summary. Summarize for the user if needed.
4. Sub-agents cannot spawn further agents. Do not put secrets in the prompt.
5. Verify before relying on a worker's edits in follow-up work.`

// agentConfig is the resolved wiring of the agent_* tools. Parent-scoped
// values (session id, cwd, model) stay callbacks because the session can
// change under us (/resume, live model switch).
type agentConfig struct {
	manager     *job.Manager
	parentID    func() string
	workDir     func() string
	parentModel func() core.ModelConfig
	lookupModel func(name string) (core.ModelConfig, bool)
	specialists func() (*specialist.Registry, error)
	configModel func(specialist string) string
}

// AgentOption configures [AgentTools].
type AgentOption func(*agentConfig)

// WithManager wires the process-level job manager. AgentTools returns no tools
// without one, so sub-agents stay unregistered.
func WithManager(manager *job.Manager) AgentOption {
	return func(cfg *agentConfig) { cfg.manager = manager }
}

// WithParentID sets the parent session attributed to spawned jobs.
func WithParentID(parentID func() string) AgentOption {
	return func(cfg *agentConfig) { cfg.parentID = parentID }
}

// WithWorkDir sets the session cwd that relative sub-agent workdirs resolve against.
func WithWorkDir(workDir func() string) AgentOption {
	return func(cfg *agentConfig) { cfg.workDir = workDir }
}

// WithParentModel sets the model children inherit when their manifest does
// not name one. The callback is read per spawn, so a live model switch
// reaches future children without reassembly.
func WithParentModel(parentModel func() core.ModelConfig) AgentOption {
	return func(cfg *agentConfig) { cfg.parentModel = parentModel }
}

// WithModelLookup resolves a manifest model name against configured models
// (including extension-served routes). A miss fails the spawn with an
// actionable error instead of silently falling back.
func WithModelLookup(lookup func(name string) (core.ModelConfig, bool)) AgentOption {
	return func(cfg *agentConfig) { cfg.lookupModel = lookup }
}

// WithConfigModel returns the configured model-name override for a
// specialist ("" → none). It yields to the manifest's own model: key.
func WithConfigModel(configModel func(specialist string) string) AgentOption {
	return func(cfg *agentConfig) { cfg.configModel = configModel }
}

// WithSpecialists sets the manifest registry getter. It is re-read on every
// spawn so newly dropped manifests apply without a restart. A nil getter or
// a failed load falls back to the built-in specialists.
func WithSpecialists(specialists func() (*specialist.Registry, error)) AgentOption {
	return func(cfg *agentConfig) { cfg.specialists = specialists }
}

// registry resolves the manifest registry. A load failure is returned, not
// swallowed: one broken manifest file must fail the spawn with the filename
// instead of silently dropping every user or project specialist.
func (cfg *agentConfig) registry() (*specialist.Registry, error) {
	if cfg.specialists != nil {
		reg, err := cfg.specialists()
		if err != nil {
			return nil, err
		}
		if reg != nil {
			return reg, nil
		}
	}
	return specialist.BuiltinsOnly(), nil
}

func (cfg *agentConfig) model() core.ModelConfig {
	if cfg.parentModel != nil {
		return cfg.parentModel()
	}
	return core.ModelConfig{}
}

// resolveChildModel picks the model a specialist runs on: the manifest's own
// model key, else the configured per-specialist override, else the parent
// session model. A manifest naming an unknown model fails the spawn; a
// broken config override falls back to the parent (matching the old
// role-model behavior of degrading instead of blocking).
func (cfg *agentConfig) resolveChildModel(m specialist.Manifest) (core.ModelConfig, error) {
	parent := cfg.model()
	if m.Model != "" {
		if cfg.lookupModel == nil {
			return core.ModelConfig{}, fmt.Errorf(
				"specialist %q names model %q but no model lookup is wired",
				m.Name,
				m.Model,
			)
		}
		resolved, ok := cfg.lookupModel(m.Model)
		if !ok {
			return core.ModelConfig{}, fmt.Errorf(
				"specialist %q names unknown model %q; add it to the models list or fix the manifest",
				m.Name,
				m.Model,
			)
		}
		return resolved, nil
	}
	if cfg.configModel != nil {
		if name := cfg.configModel(m.Name); name != "" && cfg.lookupModel != nil {
			if resolved, ok := cfg.lookupModel(name); ok {
				return resolved, nil
			}
		}
	}
	return parent, nil
}

// AgentTools returns agent_spawn, agent_wait, and agent_cancel.
// The parent id comes from WithParentID, not model args.
func AgentTools(opts ...AgentOption) []tooldef.Tool {
	cfg := agentConfig{
		parentID: func() string { return "" },
		workDir:  func() string { return "" },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.manager == nil {
		return nil
	}
	return []tooldef.Tool{
		agentSpawnTool(cfg),
		agentWaitTool(cfg),
		agentCancelTool(cfg),
	}
}

func agentSpawnTool(cfg agentConfig) tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name: "agent_spawn",
			Description: func() string {
				// The schema only lists names; a broken manifest degrades the
				// listing to built-ins but still fails the spawn later.
				reg, err := cfg.registry()
				if err != nil {
					reg = specialist.BuiltinsOnly()
				}
				return fmt.Sprintf(agentLaunchGuidance+`

Available specialists: %s

Starts asynchronously and returns job_id immediately. Use agent_wait with only job_id for the summary. Best for parallel jobs.

Concurrency cap: at most %d sub-agents run concurrently; spawning more fails (jobs are not queued).`,
					reg.Describe(), cfg.manager.MaxConcurrent())
			}(),
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"prompt": core.Object{
						"type":        "string",
						"description": "Self-contained task. Include context, scope, and exactly what the final summary must return. The sub-agent cannot ask follow-ups.",
					},
					"description": core.Object{
						"type":        "string",
						"description": "Very short label for the UI / job list (e.g. \"find auth config\").",
					},
					"specialist": core.Object{
						"type":        "string",
						"description": "Specialist manifest name to run as (default: " + defaultSpecialist + "). See Available specialists above; pick by the description.",
					},
					"workdir": core.Object{
						"type":        "string",
						"description": "Working directory for the sub-agent (default: parent session cwd).",
					},
					"timeout_sec": core.Object{
						"type":        "integer",
						"description": "Optional run timeout in seconds for the job itself (not wait).",
					},
				},
				Required: []string{"prompt"},
			},
		}),
		tooldef.WithDetail(spawnDetail),
		tooldef.WithHandler(func(ctx context.Context, in spawnInput) (tooldef.Result, error) {
			name := strings.TrimSpace(in.Specialist)
			if name == "" {
				name = defaultSpecialist
			}
			reg, err := cfg.registry()
			if err != nil {
				return tooldef.Result{}, err
			}
			m, err := reg.Resolve(name)
			if err != nil {
				return tooldef.Result{}, err
			}
			model, err := cfg.resolveChildModel(m)
			if err != nil {
				return tooldef.Result{}, err
			}
			wd, err := absCleanAt(strings.TrimSpace(in.WorkDir), cfg.workDir())
			if err != nil {
				return tooldef.Result{}, fmt.Errorf("agent_spawn workdir: %w", err)
			}
			req := job.SpawnRequest{
				Prompt:          in.Prompt,
				Description:     in.Description,
				ParentID:        cfg.parentID(),
				ParentToolUseID: tooldef.ToolCallID(ctx),
				Specialist:      m.Name,
				Instructions:    m.Prompt,
				Tools:           m.Tools,
				Model:           model,
				WorkDir:         wd,
			}
			if in.TimeoutSec > 0 {
				req.Timeout = time.Duration(in.TimeoutSec) * time.Second
			}
			info, err := cfg.manager.Spawn(ctx, req)
			if err != nil {
				return tooldef.Result{}, err
			}
			label := spawnDetail(in)
			body := mustJSON(map[string]any{
				"job_id":      info.ID,
				"status":      info.Status,
				"specialist":  info.Specialist,
				"label":       label,
				"dir":         info.Dir,
				"result_path": info.ResultPath,
			})
			return tooldef.Result{Content: body, Detail: label, Output: body}, nil
		}),
	)
}

type spawnInput struct {
	Prompt      string `json:"prompt"`
	Description string `json:"description"`
	Specialist  string `json:"specialist"`
	WorkDir     string `json:"workdir"`
	TimeoutSec  int    `json:"timeout_sec"`
}

// spawnDetail is the one-line TUI label of a spawn row. The finished row keeps
// this same label, so the title never flips to a raw job id mid-run.
func spawnDetail(in spawnInput) string {
	return specialistDetail(in.Specialist, jobLabel(in.Description, in.Prompt))
}

// jobLabel names a job for humans: the caller's description, else the head of
// the prompt. Whitespace collapses so the label stays on one TUI row.
func jobLabel(description, prompt string) string {
	if d := oneLine(description); d != "" {
		return d
	}
	return util.TruncateRunes(oneLine(prompt), 80, "…")
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// waitInput is the JSON payload of agent_wait / agent_cancel.
type waitInput struct {
	JobID      string `json:"job_id"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

func jobIDDetail(in waitInput) string {
	return in.JobID
}

// specialistDetail is the one-line TUI label: "explore: find auth". The
// specialist reads as a prefix, so the row needs no separate tool name.
func specialistDetail(specialistName, rest string) string {
	specialistName = strings.TrimSpace(specialistName)
	if specialistName == "" {
		specialistName = defaultSpecialist
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return specialistName
	}
	return specialistName + ": " + rest
}

func agentWaitTool(cfg agentConfig) tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name: "agent_wait",
			Description: `Wait for a sub-agent to finish and return its complete result.md summary.

Normally call with only job_id: {"job_id":"..."}. With timeout_sec omitted or 0, this single call waits until the job finishes and returns immediately on completion. You do not need to predict how long the job will take. Do not poll with repeated short waits.

Do independent work before waiting. For parallel jobs, spawn all first, then wait for each result you need.
Set timeout_sec only when you need control back before completion. If it returns a non-terminal status, the job is still running; omit timeout_sec on the next wait to receive the result.
A wait timeout or interrupted wait does NOT cancel the job; it keeps running until the session ends.`,
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"job_id": core.Object{
						"type":        "string",
						"description": "Job id from agent_spawn.",
					},
					"timeout_sec": core.Object{
						"type":        "integer",
						"description": "Omit or use 0 to wait until completion (recommended). Positive seconds limit only this wait, not the job. Avoid short polling timeouts.",
					},
				},
				Required: []string{"job_id"},
			},
		}),
		tooldef.WithDetail(jobIDDetail),
		tooldef.WithRun(func(ctx context.Context, input json.RawMessage) (tooldef.Result, error) {
			res, err := wait(ctx, cfg.manager, input)
			if err != nil {
				return tooldef.Result{}, err
			}
			label := specialistDetail(res.Info.Specialist, jobLabel(res.Info.Description, res.Info.Prompt))
			body := mustJSON(map[string]any{
				"job_id":      res.Info.ID,
				"status":      res.Info.Status,
				"specialist":  res.Info.Specialist,
				"label":       label,
				"error":       res.Info.Error,
				"result_path": res.Info.ResultPath,
				"summary":     res.Summary,
			})
			return tooldef.Result{
				Content: body,
				Detail:  label,
				Output:  body,
			}, nil
		}),
	)
}

func agentCancelTool(cfg agentConfig) tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name: "agent_cancel",
			Description: `Cancel a running sub-agent job. The job stops and is marked cancelled; its transcript and any partial result stay on disk under the job dir.

Canceling an already-finished job is a no-op and returns its terminal status. Prefer letting jobs finish; cancel only when the result is no longer needed.`,
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"job_id": core.Object{
						"type":        "string",
						"description": "Job id from agent_spawn.",
					},
				},
				Required: []string{"job_id"},
			},
		}),
		tooldef.WithDetail(jobIDDetail),
		tooldef.WithHandler(func(ctx context.Context, in waitInput) (tooldef.Result, error) {
			if in.JobID == "" {
				return tooldef.Result{}, fmt.Errorf("%w: job_id is required", job.ErrInvalid)
			}
			if err := cfg.manager.Cancel(ctx, in.JobID); err != nil && !errors.Is(err, job.ErrNotRunning) {
				return tooldef.Result{}, err
			}
			info, err := cfg.manager.Get(ctx, in.JobID)
			if err != nil {
				return tooldef.Result{}, err
			}
			label := specialistDetail(info.Specialist, jobLabel(info.Description, info.Prompt))
			body := mustJSON(map[string]any{
				"job_id":     info.ID,
				"status":     info.Status,
				"specialist": info.Specialist,
				"label":      label,
			})
			return tooldef.Result{Content: body, Detail: label, Output: body}, nil
		}),
	)
}

func wait(ctx context.Context, manager *job.Manager, raw json.RawMessage) (job.WaitResult, error) {
	var args waitInput
	if err := json.Unmarshal(raw, &args); err != nil {
		return job.WaitResult{}, fmt.Errorf("%w: %w", job.ErrInvalid, err)
	}
	if args.JobID == "" {
		return job.WaitResult{}, fmt.Errorf("%w: job_id is required", job.ErrInvalid)
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if args.TimeoutSec > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, time.Duration(args.TimeoutSec)*time.Second)
		defer cancel()
	}
	result, err := manager.Wait(waitCtx, args.JobID)
	if err != nil && args.TimeoutSec > 0 && errors.Is(err, job.ErrWaitTimeout) {
		// An explicit polling timeout is a normal non-terminal result for tools.
		info, getErr := manager.Get(ctx, args.JobID)
		if getErr != nil {
			return job.WaitResult{}, getErr
		}
		return job.WaitResult{Info: info}, nil
	}
	return result, err
}

func absCleanAt(path, cwd string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "."
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return "", err
		}
	} else {
		var err error
		cwd, err = filepath.Abs(cwd)
		if err != nil {
			return "", err
		}
	}
	return filepath.Clean(filepath.Join(cwd, path)), nil
}

func mustJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
