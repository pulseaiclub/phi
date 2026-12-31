package agent

import (
	"errors"
	"strings"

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

// Runtime is the process-scoped capability set engines are assembled from: the
// MCP pool and the sub-agent job manager. Each field is one capability — nil
// switches it off, and the system prompt only advertises what is present. The
// zero value is a bare session: no MCP servers, no sub-agents.
type Runtime struct {
	MCP  *mcp.Pool
	Jobs *job.Manager
	// AgentPaths are the roots for sub-agent role specs (built-ins plus custom
	// *.md roles); they feed the agent_spawn catalog and the system prompt.
	AgentPaths []string
}

// CoreTools returns the session's base tool list: the default built-in set (or
// builtin when non-nil, as narrowed by `phi run --tools`), the externally
// registered plugin tools, plus agent_* tools when Jobs is set. AgentPaths
// feeds the agent_spawn role catalog.
func (rt Runtime) CoreTools(sess *Session, builtin []tooldef.Tool, skillPaths ...string) []tooldef.Tool {
	base := builtin
	if base == nil {
		base = tools.DefaultTools(rt.MCP, skillPaths...)
	}
	extras := tools.ExtraTools()
	if rt.Jobs == nil {
		return append(base, extras...)
	}
	agentTools := agenttool.AgentTools(
		agenttool.WithManager(rt.Jobs),
		agenttool.WithParentID(sess.ID),
		agenttool.WithCatalog(roleCatalog(rt.AgentPaths)),
	)
	out := make([]tooldef.Tool, 0, len(base)+len(extras)+len(agentTools))
	out = append(out, base...)
	out = append(out, extras...)
	return append(out, agentTools...)
}

// roleCatalog maps the loaded role specs onto what the spawn tool advertises.
func roleCatalog(paths []string) []agenttool.RoleInfo {
	specs := job.LoadSpecs(paths)
	out := make([]agenttool.RoleInfo, 0, len(specs))
	for _, s := range specs {
		out = append(out, agenttool.RoleInfo{Name: s.Name, Description: s.Description})
	}
	return out
}

// agentsCatalogLine renders the role specs as the system prompt's one-line
// catalog: "`explore` (default) — desc, `review` — desc, …".
func agentsCatalogLine(paths []string) string {
	specs := job.LoadSpecs(paths)
	parts := make([]string, 0, len(specs))
	for i, s := range specs {
		part := "`" + s.Name + "`"
		if i == 0 {
			part += " (default)"
		}
		if s.Description != "" {
			part += " — " + s.Description
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// NewEngine assembles a parent engine with CoreTools (or builtin) and a system
// prompt describing this runtime's capabilities.
func (rt Runtime) NewEngine(
	model core.ModelConfig,
	sess *Session,
	builtin []tooldef.Tool,
) (*Engine, error) {
	return rt.assemble(model, sess, rt.CoreTools(sess, builtin, model.SkillPaths...))
}

// NewEngineWithTools assembles an engine that runs exactly list.
// Sub-agent roles use it with their spec tools.
func (rt Runtime) NewEngineWithTools(
	model core.ModelConfig,
	sess *Session,
	list []tooldef.Tool,
) (*Engine, error) {
	return rt.assemble(model, sess, list)
}

func (rt Runtime) assemble(
	model core.ModelConfig,
	sess *Session,
	list []tooldef.Tool,
) (*Engine, error) {
	if sess == nil {
		return nil, errors.New("agent: session is required")
	}
	var mcpServers []string
	if rt.MCP != nil {
		mcpServers = rt.MCP.ServerNames()
	}
	maxConcurrent := 0
	if rt.Jobs != nil {
		maxConcurrent = rt.Jobs.MaxConcurrent()
	}
	agents := ""
	if rt.Jobs != nil {
		agents = agentsCatalogLine(rt.AgentPaths)
	}
	system := prompt.Build(sess.Cwd(), model.SkillPaths, rt.Jobs != nil, agents, maxConcurrent, mcpServers)
	defs := tooldef.Definitions(list)

	// A plugin-served model replaces the standard provider client entirely:
	// its Lua stream function produces the events the loop consumes.
	var client llm.ChatClient = llmclient.NewClient(model, modelcfg.HooksForConfig(model), defs, system)
	if factory, ok := modelcfg.ClientForConfig(model); ok {
		client = factory(defs, system)
	}
	executor := NewExecutor(tooldef.NewRegistry(list), sess.Cwd())
	return NewEngine(model, sess, client, executor)
}
