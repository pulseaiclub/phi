package agenttool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/util"
)

// builtinRoleGuidance covers the compiled-in roles when no catalog is
// supplied (bare managers in tests).
const builtinRoleGuidance = `- explore (default): no write/edit; full bash except hard denies. Multi-hop recon / unknown location — keep tool noise out of this context.
- review: same tools as explore; diffs, checks, quality/security report — do not edit.
- worker: read/write/edit + bash; implement a scoped, self-contained change and verify. Not for open-ended exploration.`

const agentLaunchGuidance = `Launch a specialized sub-agent. Pick a role:

%s

When NOT to use any sub-agent:
- Exact file path already known — use read yourself
- Exact symbol like "class Foo" — use grep yourself
- Tiny local edit — edit/write yourself

Prompt contract:
- The child starts with a fresh conversation. It sees its role instructions and project context, but not this conversation or your tool transcript.
- Write a bounded brief, not a vague request. Include: Goal; Context (exact paths, symbols, current behavior, and relevant decisions); Scope and non-goals; Steps or questions; Acceptance criteria; Verification command or evidence; and the required final report.
- Give observable acceptance criteria. Tell the child when to stop; do not ask it to "investigate everything" or keep searching after the answer is sufficient.
- If the task is ambiguous, state the assumption to use. If blocked, require a concise blocker report instead of speculative work.
- For parallel jobs, put shared background and interfaces in every prompt that needs them. Never assume a sibling's changes or findings are visible.

Role-specific prompt shape:
- explore: ask concrete questions; name search boundaries; require paths, symbols, evidence, and a clear next step. No edits.
- review: identify the exact diff or scope; require evidence-backed findings with severity, location, impact, and fix; no edits.
- worker: name allowed files and non-goals; require implementation, focused verification, and a report of changed files, checks run, and any gaps.

Example:
# Goal
Find why <behavior> fails and recommend the smallest fix.
# Context
Relevant files: <paths>. Current evidence: <facts>. Constraints: <rules>.
# Scope
Inspect <area>. Do not touch <non-goals>.
# Acceptance
Return <specific findings or change> and cite <paths/symbols/tests>.
# Verification and report
Run <focused command>. Report findings, files inspected or changed, checks run, and blockers.

How to use:
1. Spawn jobs first, do any independent work, then use agent_wait with only job_id when you need a result. It wakes on completion; do not guess a timeout or poll. For parallel jobs, spawn all first, then wait each.
2. Stateless: the prompt is the child’s complete assignment. Include context, scope, acceptance criteria, verification, and the final report shape; do not rely on follow-up questions.
3. You only receive the final summary. Summarize for the user if needed.
4. Sub-agents cannot spawn further agents. Do not put secrets in the prompt.
5. Verify before relying on a worker's edits in follow-up work.

Starts asynchronously and returns job_id immediately. Use agent_wait with only job_id for the summary. Best for parallel jobs.

Concurrency cap: at most %d sub-agents run concurrently; extra jobs wait in a FIFO queue until a slot is available.`

// RoleInfo advertises one sub-agent role in the spawn tool docs and the
// role enum. It is plain data so callers that own the spec files (the agent
// package) can pass it in without an import cycle.
type RoleInfo struct {
	Name        string
	Description string
}

// ParentID stays a callback because the session can change under us (/resume).
type agentConfig struct {
	manager  *job.Manager
	parentID func() string
	catalog  []RoleInfo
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

// WithCatalog sets the sub-agent roles the spawn tool advertises (built-ins
// plus custom specs). Without it, only the built-in roles are listed.
func WithCatalog(catalog []RoleInfo) AgentOption {
	return func(cfg *agentConfig) { cfg.catalog = catalog }
}

// roleGuidance renders the "Pick a role" block: every catalog role, the first
// one marked as the default.
func roleGuidance(catalog []RoleInfo) string {
	if len(catalog) == 0 {
		return builtinRoleGuidance
	}
	lines := make([]string, 0, len(catalog))
	for i, r := range catalog {
		line := "- " + r.Name
		if i == 0 {
			line += " (default)"
		}
		if r.Description != "" {
			line += ": " + r.Description
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// roleNames lists the catalog roles for the enum and error hints.
func roleNames(catalog []RoleInfo) []string {
	names := make([]string, 0, len(catalog))
	for _, r := range catalog {
		names = append(names, r.Name)
	}
	return names
}

// checkCatalog rejects roles the catalog does not define, so a typo fails at
// spawn with the available roles instead of silently running as explore.
func checkCatalog(catalog []RoleInfo, role job.Role) error {
	if len(catalog) == 0 {
		return nil
	}
	if slices.Contains(roleNames(catalog), string(role)) {
		return nil
	}
	return fmt.Errorf(
		"%w: unknown role %q (available: %s)",
		job.ErrInvalid,
		string(role),
		strings.Join(roleNames(catalog), ", "),
	)
}

// AgentTools returns agent_spawn and agent_wait.
// The parent id comes from WithParentID, not model args.
func AgentTools(opts ...AgentOption) []tooldef.Tool {
	cfg := agentConfig{
		parentID: func() string { return "" },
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
	}
}

func agentSpawnTool(cfg agentConfig) tooldef.Tool {
	enum := roleNames(cfg.catalog)
	if len(enum) == 0 {
		enum = []string{string(job.RoleExplore), string(job.RoleReview), string(job.RoleWorker)}
	}
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name:        "agent_spawn",
			Description: fmt.Sprintf(agentLaunchGuidance, roleGuidance(cfg.catalog), cfg.manager.MaxConcurrent()),
			Params: &core.FunctionParameters{
				Type: "object",
				Properties: core.Object{
					"prompt": core.Object{
						"type":        "string",
						"description": "Complete child brief. The child starts with a fresh conversation and cannot ask follow-ups. Include Goal, Context with exact paths/symbols and known evidence, Scope and non-goals, Steps or questions, observable Acceptance criteria, focused Verification, and the required final report. Tell it when to stop and what to report if blocked.",
					},
					"description": core.Object{
						"type":        "string",
						"description": "Very short label for the UI / job list (e.g. \"find auth config\").",
					},
					"role": core.Object{
						"type":        "string",
						"description": "Role name from the list in the tool description. Omit for the default (explore).",
						"enum":        enum,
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
			role, err := job.ParseRole(in.Role)
			if err != nil {
				return tooldef.Result{}, err
			}
			if err := checkCatalog(cfg.catalog, role); err != nil {
				return tooldef.Result{}, err
			}
			cwd, err := tooldef.Cwd(ctx)
			if err != nil {
				return tooldef.Result{}, fmt.Errorf("agent_spawn: %w", err)
			}
			req := job.SpawnRequest{
				Prompt:          in.Prompt,
				Description:     in.Description,
				ParentID:        cfg.parentID(),
				ParentToolUseID: tooldef.ToolCallID(ctx),
				Role:            role,
				WorkDir:         cwd,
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
				"role":        info.Role,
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
	Role        string `json:"role"`
	TimeoutSec  int    `json:"timeout_sec"`
}

// spawnDetail is the one-line TUI label of a spawn row. The finished row keeps
// this same label, so the title never flips to a raw job id mid-run.
func spawnDetail(in spawnInput) string {
	return roleDetail(in.Role, jobLabel(in.Description, in.Prompt))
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

// waitInput is the JSON payload of agent_wait.
type waitInput struct {
	JobID      string `json:"job_id"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

func jobIDDetail(in waitInput) string {
	return in.JobID
}

// roleDetail is the one-line TUI label: "explore: find auth". The role reads as
// a prefix, so the row needs no separate tool name.
func roleDetail(role, rest string) string {
	r := string(job.NormalizeRole(role))
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return r
	}
	return r + ": " + rest
}

func agentWaitTool(cfg agentConfig) tooldef.Tool {
	return tooldef.NewTool(
		tooldef.WithDefinition(core.ToolDefinition{
			Name: "agent_wait",
			Description: `Wait for a sub-agent to finish and return its complete result.md summary.

Normally call with only job_id: {"job_id":"..."}. With timeout_sec omitted or 0, this single call waits until the job finishes and returns immediately on completion. You do not need to predict how long the job will take. Do not poll with repeated short waits.

Do independent work before waiting. For parallel jobs, spawn all first, then wait for each result you need.
Set timeout_sec only when you need control back before completion. If it returns a non-terminal status, the job is still running; omit timeout_sec on the next wait to receive the result.
An explicit wait timeout returns the current status and does NOT cancel the
job. If the parent tool call is interrupted, the corresponding job is
cancelled too.`,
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
			label := roleDetail(string(res.Info.Role), jobLabel(res.Info.Description, res.Info.Prompt))
			body := mustJSON(map[string]any{
				"job_id":      res.Info.ID,
				"status":      res.Info.Status,
				"role":        res.Info.Role,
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
	if ctx.Err() != nil {
		// The parent tool call was interrupted, so stop the child without waiting
		// on a slow runner. This also covers parent deadlines.
		_ = manager.RequestCancel(context.Background(), args.JobID)
		return result, err
	}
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

func mustJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
