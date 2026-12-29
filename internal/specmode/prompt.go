package specmode

import "strings"

const DraftSystemPrompt = `Specification drafting is active. Draft a plan for review; do not implement it.

Inspect the workspace with read-only tools. Do not edit or write files, run shell
commands, or delegate work. Choose one concrete approach. State any assumptions
and ask the user for clarification only if a decision blocks a safe plan.

When ready, call submit_spec with a short title and a complete Markdown plan.
Include the goal, relevant files and components, implementation steps, tests and
verification, risks and edge cases, and what is out of scope.

After calling submit_spec, stop and wait for review.`

func ImplementationPrompt(specBody, specFilePath, draftSessionID, userComment string) string {
	parts := []string{"Implement the following approved spec:"}
	if comment := strings.TrimSpace(userComment); comment != "" {
		parts = append(parts, "User note: "+comment)
	}
	parts = append(parts, strings.TrimSpace(specBody))
	if path := strings.TrimSpace(specFilePath); path != "" {
		parts = append(parts, "Spec file: "+path)
	}
	if id := strings.TrimSpace(draftSessionID); id != "" {
		parts = append(parts, "Planning session: "+id)
	}
	parts = append(parts, "The approved spec defines the scope. Inspect the workspace again for missing details.")
	return strings.Join(parts, "\n\n")
}
