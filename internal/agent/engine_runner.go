package agent

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/session"
	"github.com/pulseaiclub/phi/internal/specialist"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// EngineRunner runs a child [Engine.Loop] as a [job.Runner].
//
// Each Run creates a fresh Engine with a persisted session under <job.Dir>/session/.
// Child engines do not receive Jobs, so they have no agent_* tools, and they
// never inherit the parent's RegisterTool tools. The spawn-time model and
// manifest snapshot arrive through job.RunEnv; nothing is re-resolved here.
//
// The zero value is valid: read-only specialist tools and no extensions.
type EngineRunner struct {
	tools  []tooldef.Tool
	getExt func() extension.Extensions
}

// NewEngineRunner builds a runner for sub-agent jobs. tools replaces the
// manifest-derived tool set when non-nil. getExt supplies the parent's
// extension runner so tool_call handlers apply to children; it is called on
// every run, so pass a live getter and a reload reaches sub-agents too. A nil
// getExt disables extensions in children.
func NewEngineRunner(tools []tooldef.Tool, getExt func() extension.Extensions) EngineRunner {
	return EngineRunner{tools: tools, getExt: getExt}
}

// Run implements [job.Runner].
func (r EngineRunner) Run(ctx context.Context, env job.RunEnv) (string, error) {
	if env.Job.Dir == "" {
		return "", errors.New("agent: EngineRunner requires job Dir")
	}

	childTools, err := specialist.SpecTools(env.Job.Tools, env.Model.SkillPaths...)
	if err != nil {
		return "", err
	}
	spec := ChildSpec{Name: env.Job.Specialist, Tools: childTools, Hint: env.Job.Instructions}
	engine, err := r.newEngine(env.Job, env.Model, spec)
	if err != nil {
		return "", err
	}

	env.Log(
		fmt.Sprintf("sub-agent specialist=%s session=%s parent=%s", spec.Name, engine.session.ID(), env.Job.ParentID),
	)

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
			if env.OnProgress != nil {
				env.OnProgress(job.Progress{
					ToolUseID: e.Run.ToolUseID,
					Name:      e.Run.Name,
					Status:    e.Run.Status.String(),
					Detail:    detail,
				})
			}
		}
	}

	if path := engine.session.File(); path != "" {
		env.Log("session_file=" + path)
	}

	if lastErr != nil {
		if lastText != "" {
			_ = env.WriteResult(lastText)
		}
		return lastText, lastErr
	}
	if ctx.Err() != nil {
		return lastText, ctx.Err()
	}
	if lastText == "" {
		lastText = "sub-agent finished with no text reply"
	}
	return lastText, nil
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
