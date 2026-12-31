package agent

import (
	"strings"

	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/tools/agenttool"
)

// roleCatalog maps loaded role specs onto the spawn tool's advertised catalog.
func RoleCatalog(paths []string) []agenttool.RoleInfo {
	specs := job.LoadSpecs(paths)
	out := make([]agenttool.RoleInfo, 0, len(specs))
	for _, s := range specs {
		out = append(out, agenttool.RoleInfo{Name: s.Name, Description: s.Description})
	}
	return out
}

// agentsCatalogLine renders the role specs as the system prompt's one-line catalog.
func AgentsCatalogLine(paths []string) string {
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
