package agent

import (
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
// the built-in specs plus any custom specs in agentDirs.
func SpecForRole(role job.Role, agentDirs, skillPaths []string) ChildSpec {
	spec := ResolveSpec(string(role), agentDirs)
	return ChildSpec{
		Role:  job.Role(spec.Name),
		Tools: specTools(spec, skillPaths),
		Hint:  spec.Body,
	}
}

// specTools maps a spec's tool selection tokens onto concrete tools. Tokens
// are applied in order: "read-only" and "default" select a base set, a tool
// name adds one tool to it. An unknown token is logged and ignored; with no
// usable selection the role falls back to the read-only set, so a typo in a
// custom spec degrades to no write access instead of too much.
func specTools(spec *Spec, skillPaths []string) []tooldef.Tool {
	// Both sets are built lazily: a read-only spec never pays for the full list.
	var readonly, full []tooldef.Tool
	readonlySet := func() []tooldef.Tool {
		if readonly == nil {
			readonly = tools.ReadonlyTools(nil, skillPaths...)
		}
		return readonly
	}
	fullSet := func() []tooldef.Tool {
		if full == nil {
			full = tools.DefaultTools(nil, skillPaths...)
		}
		return full
	}

	var out []tooldef.Tool
	for _, tok := range spec.Tools {
		switch tok {
		case "read-only":
			out = mergeTools(out, readonlySet())
		case "default":
			out = mergeTools(out, fullSet())
		default:
			if t, ok := findTool(tok, fullSet()); ok {
				out = mergeTools(out, []tooldef.Tool{t})
			} else {
				debuglog.Logf("agents: spec %q: unknown tool %q ignored", spec.Name, tok)
			}
		}
	}
	if out == nil {
		return readonlySet()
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
