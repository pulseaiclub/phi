package agent

import (
	"github.com/pulseaiclub/phi/internal/job"
	"github.com/pulseaiclub/phi/internal/tools"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

// ChildSpec is the capability profile for a sub-agent role.
type ChildSpec struct {
	Role  job.Role
	Tools []tooldef.Tool
	Hint  string // role instructions for the child system prompt
}

// SpecForRole returns the tools and instructions for a role.
func SpecForRole(role job.Role, skillPaths ...string) ChildSpec {
	role = job.NormalizeRole(string(role))
	switch role {
	case job.RoleWorker:
		return ChildSpec{
			Role:  job.RoleWorker,
			Tools: tools.DefaultTools(nil, skillPaths...), // no agent_*; writable
			Hint:  workerSummaryHint,
		}
	case job.RoleReview:
		return ChildSpec{
			Role:  job.RoleReview,
			Tools: tools.ReadonlyTools(nil, skillPaths...),
			Hint:  reviewSummaryHint,
		}
	default:
		return ChildSpec{
			Role:  job.RoleExplore,
			Tools: tools.ReadonlyTools(nil, skillPaths...),
			Hint:  exploreSummaryHint,
		}
	}
}

const childContext = `You start in the parent's working directory, without its conversation or tool results. Use the assignment and project instructions. If key information is missing, report the gap rather than guessing.
You cannot spawn further agents. The parent receives your final reply, not your tool transcript.`

const exploreSummaryHint = `You are an explore sub-agent. You cannot modify files. Trace the question to the relevant code; report paths and symbols, what they establish, and where the parent should look next.

` + childContext

const reviewSummaryHint = `You are a review sub-agent. Inspect the diff and run relevant checks without editing files. Lead with must-fix findings and their locations; distinguish observed failures from untested risks. If no issues are found, say so.

` + childContext

const workerSummaryHint = `You are a worker sub-agent. Implement only the assigned change. Report files changed, checks run and their results, and anything left unverified.

` + childContext
