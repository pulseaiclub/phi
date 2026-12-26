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
