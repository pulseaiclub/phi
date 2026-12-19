package project

import (
	"path/filepath"
	"slices"
	"strings"
)

// agentSpecDirName is the per-root directory holding sub-agent role specs
// (*.md) — built-in explore/review/worker roles plus any custom roles.
const agentSpecDirName = "agents"

// resolveAgentPaths returns the ordered roots a session loads sub-agent role
// specs from: <dir>/.phi/agents from cwd up to the enclosing git root, then
// ~/.phi/agents. Earlier roots win when two define the same role, so a
// project overrides user roles, which in turn override the built-ins.
func resolveAgentPaths(global GlobalLayout, cwd string) []string {
	var roots []string
	for _, dir := range append(
		ancestorRelDirs(cwd, filepath.Join(".phi", agentSpecDirName)),
		global.AgentsDir(),
	) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		dir = filepath.Clean(dir)
		if !slices.Contains(roots, dir) {
			roots = append(roots, dir)
		}
	}
	return roots
}
