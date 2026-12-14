package specialist

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pulseaiclub/phi/internal/tools/bashtool"
	"github.com/pulseaiclub/phi/internal/tools/edittool"
	"github.com/pulseaiclub/phi/internal/tools/findtool"
	"github.com/pulseaiclub/phi/internal/tools/greptool"
	"github.com/pulseaiclub/phi/internal/tools/lstool"
	"github.com/pulseaiclub/phi/internal/tools/readtool"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/tools/writetool"
)

// toolCategories maps manifest category names to concrete tool ids.
// read-only keeps bash registered for inspection: hard-denied destructive
// commands still fail, and recon without builds/tests is crippled.
var toolCategories = map[string][]string{
	"read-only": {"bash", "read", "grep", "ls", "find"},
	"edit":      {"bash", "read", "grep", "ls", "find", "edit", "write"},
}

// toolBuilders builds one tooldef.Tool per manifest tool id. The MCP pool
// stays nil: sub-agent engines get no MCP pool, so mcp:// access fails with
// a clear error instead of silently inheriting the parent's servers.
var toolBuilders = map[string]func(skillPaths []string) tooldef.Tool{
	"bash":  func(_ []string) tooldef.Tool { return bashtool.BashTool() },
	"read":  func(sp []string) tooldef.Tool { return readtool.ReadTool(nil, sp...) },
	"grep":  func(_ []string) tooldef.Tool { return greptool.GrepTool() },
	"ls":    func(_ []string) tooldef.Tool { return lstool.LsTool(nil) },
	"find":  func(_ []string) tooldef.Tool { return findtool.FindTool() },
	"edit":  func(_ []string) tooldef.Tool { return edittool.EditTool() },
	"write": func(_ []string) tooldef.Tool { return writetool.WriteTool(nil) },
}

// SpecTools maps manifest tool entries (categories or ids) to a concrete
// child tool set, deduplicated in first-occurrence order. An empty list
// defaults to read-only. Unknown entries fail with the valid names, so a
// manifest typo surfaces at spawn time, not mid-run.
func SpecTools(entries []string, skillPaths ...string) ([]tooldef.Tool, error) {
	if len(entries) == 0 {
		entries = []string{"read-only"}
	}
	var ids []string
	for _, e := range entries {
		if cat, ok := toolCategories[e]; ok {
			ids = append(ids, cat...)
			continue
		}
		if _, ok := toolBuilders[e]; ok {
			ids = append(ids, e)
			continue
		}
		return nil, fmt.Errorf("unknown tool %q for sub-agent (want categories read-only, edit, or tools %s)",
			e, strings.Join(slices.Sorted(maps.Keys(toolBuilders)), ", "))
	}
	paths := append([]string(nil), skillPaths...)
	out := make([]tooldef.Tool, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, toolBuilders[id](paths))
	}
	return out, nil
}
