package commands

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/listpicker"
	"github.com/pulseaiclub/phi/internal/components/listrows"
	"github.com/pulseaiclub/phi/internal/components/toast"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

type recordingShotComposer struct {
	input  string
	items  []listpicker.Item
	cfg    listpicker.ShowConfig
	accept func(listpicker.Item)
}

func (c *recordingShotComposer) AppendInput(text string) {
	if c.input != "" {
		c.input += "\n\n"
	}
	c.input += text
}

func (c *recordingShotComposer) ShowList(
	items []listpicker.Item,
	cfg listpicker.ShowConfig,
	onAccept func(listpicker.Item),
	_ func(listpicker.Item),
) {
	c.items = items
	c.cfg = cfg
	c.accept = onAccept
}

func TestShotsCommandLoadsAndInsertsShot(t *testing.T) {
	path := writeShotFixture(t, `shots:
  - name: simplify
    description: Simplify the diff
    prompt: |-
      Remove unnecessary code.
`)
	bus := controller.NewBus(nil)
	comp := &recordingShotComposer{input: "Check this change."}
	cmd := &ShotsCommands{Bus: bus, GlobalPath: path, composer: comp}
	r := NewCommandRegistry()
	cmd.Register(r)

	require.True(t, r.DispatchSlash("/shot", NewContext(bus)))
	require.Len(t, comp.items, 1)
	assert.Equal(t, listrows.ShotConfig(), comp.cfg)
	require.NotNil(t, comp.accept)
	comp.accept(comp.items[0])

	assert.Equal(t, "Check this change.\n\nRemove unnecessary code.", comp.input)
	assert.Empty(t, bus.Drain(), "inserting a shot must not submit or toast")
}

func TestShotsCommandReloadsFile(t *testing.T) {
	path := writeShotFixture(t, "shots:\n  - {name: first, prompt: one}\n")
	comp := &recordingShotComposer{}
	cmd := &ShotsCommands{Bus: controller.NewBus(nil), GlobalPath: path, composer: comp}
	cmd.Show()
	require.Len(t, comp.items, 1)

	require.NoError(t, os.WriteFile(path, []byte("shots:\n  - {name: second, prompt: two}\n"), 0o600))
	cmd.Show()
	require.Len(t, comp.items, 1)
	assert.Equal(t, "second", comp.items[0].ID)
}

func TestShotsCommandEmptyAndInvalidFilesSkipPicker(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		message   string
		toastKind toast.ToastKind
	}{
		{name: "missing", message: "No shots found", toastKind: toast.ToastWarning},
		{name: "invalid", content: "shots: [\n", message: "parse shots", toastKind: toast.ToastError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shots.yaml")
			if tt.content != "" {
				require.NoError(t, os.WriteFile(path, []byte(tt.content), 0o600))
			}
			bus := controller.NewBus(nil)
			comp := &recordingShotComposer{}
			cmd := &ShotsCommands{Bus: bus, GlobalPath: path, composer: comp}

			cmd.Show()

			assert.Nil(t, comp.items)
			got := drainToastMsg(t, bus)
			assert.Contains(t, got.Message, tt.message)
			assert.Equal(t, tt.toastKind, got.Kind)
			if tt.toastKind == toast.ToastError {
				assert.Equal(t, 5*time.Second, got.Duration)
			}
		})
	}
}

func writeShotFixture(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shots.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}
