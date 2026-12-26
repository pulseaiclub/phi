package commands

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/agent/prompt"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// promptSubmitter submits a prompt to the agent and reports busy state.
// *submit.Submitter satisfies it.
type promptSubmitter interface {
	IsBusy() bool
	Submit(text string)
}

// InitCommands owns /init: it submits a bootstrap prompt that has the agent
// investigate the repository and write (or refine) the AGENTS.md phi loads as
// project context. The run itself is a normal agent turn, so tools, transcript,
// and the AGENTS.md write path are exactly the standard ones.
type InitCommands struct {
	Bus *controller.Bus
	// Dir is the workspace the AGENTS.md is written to.
	Dir       string
	Submitter promptSubmitter
}

// NewInitCommands builds the /init handler.
func NewInitCommands(bus *controller.Bus, dir string, submitter promptSubmitter) *InitCommands {
	return &InitCommands{Bus: bus, Dir: dir, Submitter: submitter}
}

// Register wires /init into r.
func (i *InitCommands) Register(r *CommandRegistry) {
	r.Register(Command{
		Name:        "init",
		Description: "Investigate this repo and write AGENTS.md",
		Slash:       true,
		Run: func(_ Context, _ []string) {
			i.Run()
		},
	})
}

// Run submits the bootstrap prompt. It rides the normal submit path, so it
// waits like any user prompt when a reply is already running.
func (i *InitCommands) Run() {
	if i.Submitter == nil {
		return // no submit surface in this wiring (partial test stubs)
	}
	if i.Submitter.IsBusy() {
		i.toast("Cannot run /init while a reply or command is running", toast.ToastWarning)
		return
	}
	i.Submitter.Submit(buildInitPrompt(i.Dir))
	i.toast("Investigating the repository — writing AGENTS.md", toast.ToastSuccess)
}

// buildInitPrompt returns the /init bootstrap prompt for dir. An existing
// context file (AGENTS.md / CLAUDE.md) turns the run into a refinement pass so
// user-written rules survive.
func buildInitPrompt(dir string) string {
	// One directory for both the base lookup and the write target: naming a
	// vague "workspace root" lets the agent write above dir while the lookup
	// only sees dir, so an existing AGENTS.md there would not be refined.
	outPath := filepath.Join(dir, "AGENTS.md")
	var b strings.Builder
	b.WriteString(
		"Generate an AGENTS.md for this repository so future phi sessions start with the right project context.\n\n",
	)
	if name, ok := prompt.FindContextFile(dir); ok {
		b.WriteString(
			name + " already exists — treat it as the base: keep the rules that are still correct, fix what is stale, and fill the gaps. Do not delete content you cannot verify is wrong.\n\n",
		)
	}
	b.WriteString(
		`Investigate the repository first: README / CONTRIBUTING, build and test configuration (Makefile, justfile, go.mod, package.json, …), directory layout, and the conventions the code actually follows.

Then write ` + outPath + ` with these sections, omitting any that do not apply:
- One-line description of what the project is.
- Build / test / lint commands (the exact commands a contributor runs).
- Project conventions (naming, layout, idioms, dependency policy).
- Things to avoid (generated files, vendored directories, gotchas).

Keep it tight — aim for under ~60 lines. Prefer imperative, specific rules ("run make test", not "you could test"). No secrets, no machine-specific paths.

When done, briefly summarize what you wrote.`,
	)
	return b.String()
}

func (i *InitCommands) toast(msg string, kind toast.ToastKind) {
	publishToast(i.Bus, msg, kind, 4*time.Second)
}
