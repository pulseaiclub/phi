package agent

import (
	"fmt"

	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// ChildSpec is the capability profile for a sub-agent role.
type ChildSpec struct {
	Role  job.Role
	Tools []tooldef.Tool
	Hint  string // appended to the child prompt
}

// SpecForRole returns tools and a closing hint for a role, resolved against
// the built-in specs plus any custom specs in agentDirs. The spec itself is
// job-domain state (see internal/job); this wires it to concrete tools.
//
// An empty role keeps the legacy default (explore) — fresh jobs always carry
// a normalized role, so only direct construction hits that branch. A named
// role that no spec defines is an error: the job must fail rather than
// silently run as another role after its spec file changed on disk.
func SpecForRole(role job.Role, agentDirs, skillPaths []string) (ChildSpec, error) {
	name := string(role)
	if name == "" {
		name = string(job.RoleExplore)
	}
	spec, err := job.LookupSpec(name, agentDirs)
	if err != nil {
		return ChildSpec{}, err
	}
	return ChildSpec{
		Role:  job.Role(spec.Name),
		Tools: specTools(spec, skillPaths),
		Hint:  spec.Body,
	}, nil
}

// specTools maps a spec's tool names onto concrete tools, in order. An
// unknown name is logged and ignored; with no usable name the role falls
// back to the read-only set, so a typo in a spec degrades to no write access
// instead of too much.
func specTools(spec *job.Spec, skillPaths []string) []tooldef.Tool {
	full := tools.DefaultTools(nil, skillPaths...)
	var out []tooldef.Tool
	for _, name := range spec.Tools {
		if t, ok := findTool(name, full); ok {
			out = mergeTools(out, []tooldef.Tool{t})
			continue
		}
		debuglog.Handle(fmt.Errorf("agents: spec %q: unknown tool %q ignored", spec.Name, name))
	}
	if out == nil {
		return tools.ReadonlyTools(nil, skillPaths...)
	}
	return out
}

func findTool(name string, list []tooldef.Tool) (tooldef.Tool, bool) {
	for _, t := range list {
		if t.Definition.Name == name {
			return t, true
		}
	}
	return tooldef.Tool{}, false
}

// mergeTools appends add that are not already in out, keeping order.
func mergeTools(out, add []tooldef.Tool) []tooldef.Tool {
	for _, t := range add {
		if _, dup := findTool(t.Definition.Name, out); !dup {
			out = append(out, t)
		}
	}
	return out
}
