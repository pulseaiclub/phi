package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

// stubInitSubmitter records what /init submits and what the busy guard says.
type stubInitSubmitter struct {
	busy   bool
	prompt string
}

func (s *stubInitSubmitter) IsBusy() bool { return s.busy }

func (s *stubInitSubmitter) Submit(text string) { s.prompt = text }

func TestInitCommandsRegistersSlash(t *testing.T) {
	r := NewCommandRegistry()
	init := NewInitCommands(nil, t.TempDir(), &stubInitSubmitter{})
	init.Register(r)

	cmds := r.SlashCommands()
	require.Len(t, cmds, 1)
	assert.Equal(t, "init", cmds[0].Name)
	assert.True(t, cmds[0].Slash)
	assert.Equal(t, "/init", r.LookupInsert("init"), "bare /init runs without args")
}

func TestInitCommandsRunSubmitsBootstrapPrompt(t *testing.T) {
	bus := controller.NewBus(nil)
	sub := &stubInitSubmitter{}
	init := NewInitCommands(bus, t.TempDir(), sub)
	init.Run()

	require.NotEmpty(t, sub.prompt, "run must submit the bootstrap prompt")
	assert.Contains(t, sub.prompt, "AGENTS.md")
	assert.NotContains(t, sub.prompt, "already exists", "fresh workspace must not claim a base file")

	toasts := drainInitToasts(bus)
	require.Len(t, toasts, 1)
	assert.Equal(t, toast.ToastSuccess, toasts[0].Kind)
}

func TestInitCommandsRunRefusesWhileBusy(t *testing.T) {
	bus := controller.NewBus(nil)
	sub := &stubInitSubmitter{busy: true}
	init := NewInitCommands(bus, t.TempDir(), sub)
	init.Run()

	assert.Empty(t, sub.prompt, "busy agent must not receive the prompt")
	toasts := drainInitToasts(bus)
	require.Len(t, toasts, 1)
	assert.Equal(t, toast.ToastWarning, toasts[0].Kind)
}

func TestInitCommandsRunWithoutSubmitter(t *testing.T) {
	init := NewInitCommands(controller.NewBus(nil), t.TempDir(), nil)
	init.Run() // partial test wiring has no submit surface; must not panic
}

func TestInitCommandsPromptRefinesExistingContextFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("claude rules"), 0o600))

	prompt := buildInitPrompt(dir)
	assert.Contains(t, prompt, "CLAUDE.md already exists")
	assert.Contains(t, prompt, "keep the rules that are still correct")
}

func TestInitCommandsPromptPrefersAGENTSOverCLAUDE(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("agents rules"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("claude rules"), 0o600))

	prompt := buildInitPrompt(dir)
	assert.Contains(t, prompt, "AGENTS.md already exists")
	assert.NotContains(t, prompt, "CLAUDE.md already exists")
}

// TestInitCommandsPromptSubdirectoryPinsOutputDir covers /init run from a repo
// subdirectory: the refinement base is looked up in dir and the prompt names
// dir's own AGENTS.md as the write target — never the repo root above it.
func TestInitCommandsPromptSubdirectoryPinsOutputDir(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "pkg")
	require.NoError(t, os.MkdirAll(pkg, 0o755))

	// A root AGENTS.md sits above the output dir: it must not be named as the
	// base, or the agent would refine a file it is about to overwrite elsewhere.
	require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("root rules"), 0o600))
	got := buildInitPrompt(pkg)
	assert.NotContains(t, got, "already exists", "the base lookup must not reach above the output dir")
	assert.Contains(t, got, filepath.Join(pkg, "AGENTS.md"), "output path must be dir's own file")

	// A context file beside the output path is the base for that same write.
	require.NoError(t, os.WriteFile(filepath.Join(pkg, "CLAUDE.md"), []byte("pkg rules"), 0o600))
	got = buildInitPrompt(pkg)
	assert.Contains(t, got, "CLAUDE.md already exists")
	assert.Contains(t, got, filepath.Join(pkg, "AGENTS.md"), "base and write target must share one directory")
}

// drainInitToasts returns every toast queued on bus and empties it.
func drainInitToasts(bus *controller.Bus) []controller.ToastMsg {
	var out []controller.ToastMsg
	for _, m := range bus.Drain() {
		if tm, ok := m.(controller.ToastMsg); ok {
			out = append(out, tm)
		}
	}
	return out
}
