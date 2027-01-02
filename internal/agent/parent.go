package agent

import (
	"github.com/pulseaiclub/phi/internal/agent/prompt"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/llm"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/mcp"
	modelcfg "github.com/pulseaiclub/phi/internal/project/model"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// NewParentEngine assembles a parent engine for sess: the default built-in
// tools (or builtin when narrowed by `phi run --tools`), registered plugin
// tools, plus agent_* tools when jobs is non-nil; a system prompt advertising
// exactly those capabilities; and, for a plugin-served model, the registered
// chat client instead of the standard provider client. mcpPool and jobs may
// be nil. Every parent entrypoint (TUI, headless run, controller engine
// swaps) funnels through here.
func NewParentEngine(
	model core.ModelConfig,
	sess *Session,
	mcpPool *mcp.Pool,
	jobs *job.Manager,
	builtin []tooldef.Tool,
) (*Engine, error) {
	base := builtin
	if base == nil {
		base = tools.DefaultTools(mcpPool, model.SkillPaths...)
	}
	base = append(base, tools.ExtraTools()...)
	if jobs != nil {
		base = append(base, agenttool.AgentTools(
			agenttool.WithManager(jobs),
			agenttool.WithParentID(sess.ID),
			agenttool.WithCatalog(roleCatalog(model.AgentPaths)),
		)...)
	}

	mcpServers := []string(nil)
	if mcpPool != nil {
		mcpServers = mcpPool.ServerNames()
	}
	agents := ""
	maxConcurrent := 0
	if jobs != nil {
		agents = agentsCatalogLine(model.AgentPaths)
		maxConcurrent = jobs.MaxConcurrent()
	}
	system := prompt.Build(sess.Cwd(), model.SkillPaths, jobs != nil, agents, maxConcurrent, mcpServers)
	defs := tooldef.Definitions(base)

	// A plugin-served model replaces the standard provider client entirely:
	// its stream function produces the events the loop consumes.
	var client llm.ChatClient
	if factory, ok := modelcfg.ClientForConfig(model); ok {
		client = factory(defs, system)
	} else {
		client = llmclient.NewClient(model, modelcfg.HooksForConfig(model), defs, system)
	}
	return NewEngine(model, sess, client, NewExecutor(tooldef.NewRegistry(base), sess.Cwd()))
}
