package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"path/filepath"
	"strings"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// EngineRunner runs a child [Engine.Loop] as a [job.Runner].
//
// Each Run creates a fresh Engine with a persisted session under <job.Dir>/session/.
// Child engines do not receive Jobs, so they have no agent_* tools, and they
// Model extensions are shared through the runner. The job manager supplies a
// model snapshot for each run.
//
// The zero value is valid: role spec tools (see SpecForRole) and no extensions.
type EngineRunner struct {
	tools  []tooldef.Tool
	getExt func() extension.Extensions
}

// NewEngineRunner builds a runner for sub-agent jobs. tools replaces the role
// spec tools when non-nil. getExt supplies the parent's extension runner so
// tool_call handlers apply to children; it is called on every run, so pass a
// live getter and a reload reaches sub-agents too. A nil getExt disables
// extensions in children.
func NewEngineRunner(tools []tooldef.Tool, getExt func() extension.Extensions) EngineRunner {
	return EngineRunner{tools: tools, getExt: getExt}
}

// Run implements [job.Runner]: it streams job.EventProgress updates while the
// child loop runs, then yields exactly one terminal job.EventDone carrying
// the summary; a non-nil paired error fails the run.
func (r EngineRunner) Run(ctx context.Context, env job.RunEnv) iter.Seq2[job.Event, error] {
	return func(yield func(job.Event, error) bool) {
		if env.Job.Dir == "" {
			yield(job.Event{Kind: job.EventDone}, errors.New("agent: EngineRunner requires job Dir"))
			return
		}

		spec, err := SpecForRole(env.Job.Role, env.Model.AgentPaths, env.Model.SkillPaths)
		if err != nil {
			// The parent admitted this role from its catalog snapshot; if the
			// spec is gone by run time, fail the job instead of substituting
			// another role's definition.
			yield(
				job.Event{Kind: job.EventDone},
				fmt.Errorf("%w (spec file deleted or invalid since the session started)", err),
			)
			return
		}
		engine, err := r.newEngine(env.Job, env.Model, spec)
		if err != nil {
			yield(job.Event{Kind: job.EventDone}, err)
			return
		}

		env.Log(fmt.Sprintf("sub-agent role=%s session=%s parent=%s", spec.Role, engine.session.ID(), env.Job.ParentID))

		prompt := env.Job.Prompt
		if env.Job.Description != "" {
			prompt = env.Job.Description + "\n\n" + prompt
		}
		prompt = prompt + "\n\n" + spec.Hint

		var (
			lastText string
			lastErr  error
		)
		for ev, loopErr := range engine.Loop(ctx, prompt, LoopOpts{}) {
			if loopErr != nil {
				lastErr = loopErr
				env.Log("error: " + loopErr.Error())
				break
			}
			switch e := ev.(type) {
			case session.AssistantMessageUpdate:
				if e.Message.State == session.StateComplete {
					if t := strings.TrimSpace(e.Message.FlatText()); t != "" {
						lastText = t
					}
				}
			case session.ToolData:
				detail := e.Run.Detail
				if detail == "" {
					detail = e.Run.Name
				}
				env.Log(fmt.Sprintf("tool %s %s: %s", e.Run.Name, e.Run.Status, detail))
				progress := job.Event{Kind: job.EventProgress, Progress: job.Progress{
					ToolUseID: e.Run.ToolUseID,
					Name:      e.Run.Name,
					Status:    e.Run.Status.String(),
					Detail:    detail,
				}}
				if !yield(progress, nil) {
					return
				}
			}
		}

		if path := engine.session.File(); path != "" {
			env.Log("session_file=" + path)
		}

		if lastErr == nil && ctx.Err() != nil {
			lastErr = ctx.Err()
		}
		if lastErr == nil && lastText == "" {
			lastText = "sub-agent finished with no text reply"
		}
		yield(job.Event{Kind: job.EventDone, Summary: lastText}, lastErr)
	}
}

func (r EngineRunner) newEngine(meta job.Meta, cfg core.ModelConfig, spec ChildSpec) (*Engine, error) {
	cwd := meta.WorkDir
	if cwd == "" {
		cwd = "."
	}

	toolList := r.tools
	if toolList == nil {
		toolList = spec.Tools
	}

	var extRunner extension.Extensions
	if r.getExt != nil {
		extRunner = r.getExt()
	}

	sess, err := NewSession(
		WithCwd(cwd),
		WithSessionDir(filepath.Join(meta.Dir, "session")),
		WithPersist(true),
		WithParentID(meta.ParentID),
	)
	if err != nil {
		return nil, err
	}
	// A child inherits the runner (tool_call handlers) but no capability:
	// no MCP pool, no jobs, and the role tool list verbatim — extension tools
	// are never inherited.
	return Runtime{}.NewEngineWithTools(cfg, sess, extRunner, toolList)
}
