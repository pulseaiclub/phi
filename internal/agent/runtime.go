package agent

import (
	"context"
	"errors"
	"iter"
	"strings"

	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/agent/prompt"
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/llm"
	llmclient "github.com/pulseaiclub/phi/internal/llm/client"
	"github.com/pulseaiclub/phi/internal/llm/extmodel"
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
//
// The extension runner is deliberately not a field. It is owned per engine, not
// per process: parents run its RegisterTool tools, sub-agents do not. Each
// assembly method therefore takes the runner as an argument and nothing has to
// be filled in after construction.
type Runtime struct {
	MCP  *mcp.Pool
	Jobs *job.Manager
	// AgentPaths are the roots for sub-agent role specs (built-ins plus custom
	// *.md roles); they feed the agent_spawn catalog and the system prompt.
	AgentPaths []string
}

// extOrDisabled returns a non-nil runner. Concrete runners are nil-safe, so
// only a nil interface needs the swap.
func extOrDisabled(ext extension.Extensions) extension.Extensions {
	if ext == nil {
		return extension.DisabledExtensions()
	}
	return ext
}

// CoreTools returns the session's base tool list: the default built-in set (or
// builtin when non-nil, as narrowed by `phi run --tools`) plus agent_* tools
// when Jobs is set. Extension tools are not part of it; see engineTools.
// AgentPaths feeds the agent_spawn role catalog.
//
// The extension host receives this list as BaseTools, so it must match what the
// engine starts from — otherwise extensions would see their own tools as base.
func (rt Runtime) CoreTools(sess *Session, builtin []tooldef.Tool, skillPaths ...string) []tooldef.Tool {
	base := builtin
	if base == nil {
		base = tools.DefaultTools(rt.MCP, skillPaths...)
	}
	if rt.Jobs == nil {
		return base
	}
	agentTools := agenttool.AgentTools(
		agenttool.WithManager(rt.Jobs),
		agenttool.WithParentID(sess.ID),
		agenttool.WithCatalog(roleCatalog(rt.AgentPaths)),
	)
	out := make([]tooldef.Tool, 0, len(base)+len(agentTools))
	out = append(out, base...)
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

// engineTools is CoreTools plus the tools extensions registered with
// RegisterTool. Only parent engines get it: sub-agents never inherit extension
// tools.
func (rt Runtime) engineTools(
	sess *Session,
	ext extension.Extensions,
	builtin []tooldef.Tool,
	skillPaths ...string,
) []tooldef.Tool {
	coreTools := rt.CoreTools(sess, builtin, skillPaths...)
	extTools := ext.ExtensionTools()
	if len(extTools) == 0 {
		return coreTools
	}
	out := make([]tooldef.Tool, 0, len(coreTools)+len(extTools))
	out = append(out, coreTools...)
	return append(out, extTools...)
}

// NewEngine assembles a parent engine: CoreTools (or builtin), this runner's
// RegisterTool tools, the extension-served model when one matches, and a system
// prompt describing this runtime's capabilities.
func (rt Runtime) NewEngine(
	model core.ModelConfig,
	sess *Session,
	ext extension.Extensions,
	builtin []tooldef.Tool,
) (*Engine, error) {
	ext = extOrDisabled(ext)
	return rt.assemble(model, sess, ext, rt.engineTools(sess, ext, builtin, model.SkillPaths...), "")
}

// NewEngineWithTools assembles an engine that runs exactly list, with no
// extension tools added. Sub-agent roles use it with their spec tools.
func (rt Runtime) NewEngineWithTools(
	model core.ModelConfig,
	sess *Session,
	ext extension.Extensions,
	list []tooldef.Tool,
) (*Engine, error) {
	return rt.NewEngineWithToolsAndPrompt(model, sess, ext, list, "")
}

// NewEngineWithToolsAndPrompt runs exactly list. A non-empty system prompt
// replaces the entire runtime prompt, including project and capability context.
func (rt Runtime) NewEngineWithToolsAndPrompt(
	model core.ModelConfig,
	sess *Session,
	ext extension.Extensions,
	list []tooldef.Tool,
	systemPrompt string,
) (*Engine, error) {
	return rt.assemble(model, sess, extOrDisabled(ext), list, systemPrompt)
}

func (rt Runtime) assemble(
	model core.ModelConfig,
	sess *Session,
	ext extension.Extensions,
	list []tooldef.Tool,
	system string,
) (*Engine, error) {
	if sess == nil {
		return nil, errors.New("agent: session is required")
	}
	if system == "" {
		var mcpServers []string
		if rt.MCP != nil {
			mcpServers = rt.MCP.ServerNames()
		}
		maxConcurrent := 0
		agents := ""
		if rt.Jobs != nil {
			maxConcurrent = rt.Jobs.MaxConcurrent()
			agents = agentsCatalogLine(rt.AgentPaths)
		}
		system = prompt.Build(sess.Cwd(), model.SkillPaths, rt.Jobs != nil, agents, maxConcurrent, mcpServers)
	}
	defs := tooldef.Definitions(list)

	var client llm.ChatClient
	if route, ok := ext.LookupModel(model.Name); ok && route.ExtConn() {
		stream := func(ctx context.Context, req pxb.ModelInvoke) (iter.Seq2[pxb.ModelStreamEvent, error], error) {
			return ext.ModelStream(ctx, route, req)
		}
		client = extmodel.New(route.Reg.Name, stream, model, defs, system)
	} else {
		client = llmclient.NewClient(model, modelcfg.HooksForConfig(model), defs, system)
	}

	executor := NewExecutor(tooldef.NewRegistry(list), sess.Cwd(), ext)
	return NewEngine(model, sess, client, executor)
}
