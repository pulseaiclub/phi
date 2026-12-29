package tools

import (
	"github.com/pulseaiclub/phi/internal/mcp"
	"github.com/pulseaiclub/phi/internal/tools/bashtool"
	"github.com/pulseaiclub/phi/internal/tools/edittool"
	"github.com/pulseaiclub/phi/internal/tools/findtool"
	"github.com/pulseaiclub/phi/internal/tools/greptool"
	"github.com/pulseaiclub/phi/internal/tools/lstool"
	"github.com/pulseaiclub/phi/internal/tools/readtool"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/tools/writetool"
)

// DefaultTools returns the built-in agent tool set. mcpPool wires ls/read/write
// to resolve mcp:// URLs; skillPaths supplies the roots for skills:// reads.
func DefaultTools(mcpPool *mcp.Pool, skillPaths ...string) []tooldef.Tool {
	return []tooldef.Tool{
		readtool.ReadTool(mcpPool, skillPaths...),
		greptool.GrepTool(),
		findtool.FindTool(),
		lstool.LsTool(mcpPool),
		edittool.EditTool(),
		bashtool.BashTool(),
		writetool.WriteTool(mcpPool),
	}
}

// ReadonlyTools returns exploration tools without write/edit.
// Bash remains registered; pair with ModeReadonly (and typically
// ChildPolicy) so write/edit stay denied while non-deny bash is allowed.
func ReadonlyTools(mcpPool *mcp.Pool, skillPaths ...string) []tooldef.Tool {
	return []tooldef.Tool{
		bashtool.BashTool(),
		readtool.ReadTool(mcpPool, skillPaths...),
		greptool.GrepTool(),
		lstool.LsTool(mcpPool),
		findtool.FindTool(),
	}
}

// SpecDraftTools limits /spec drafting to local, read-only exploration.
// Nil MCP pools prevent read and ls from contacting external servers.
func SpecDraftTools(skillPaths ...string) []tooldef.Tool {
	return []tooldef.Tool{
		readtool.ReadTool(nil, skillPaths...),
		greptool.GrepTool(),
		findtool.FindTool(),
		lstool.LsTool(nil),
	}
}
