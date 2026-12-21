package debuglog

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// saveState snapshots the package globals and installs cleanup that restores
// them, so tests never leak an open file or toggle into other tests.
func saveState(t *testing.T) {
	t.Helper()
	mu.Lock()
	prevFile, prevEnabled, prevChecked := file, enabled, checked
	file, enabled, checked = nil, false, false
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		if file != nil {
			_ = file.Close()
		}
		file, enabled, checked = prevFile, prevEnabled, prevChecked
		mu.Unlock()
	})
}

func TestSetEnabledOverridesEnv(t *testing.T) {
	t.Setenv("PHI_DEBUG", "1")
	saveState(t)
	assert.True(t, Enabled())

	SetEnabled(false)
	assert.False(t, Enabled())
	SetEnabled(true)
	assert.True(t, Enabled())
}

func TestHandleWritesOnlyWhenEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.log")
	t.Setenv("PHI_DEBUG_FILE", path)
	t.Setenv("PHI_DEBUG", "")
	saveState(t)

	SetEnabled(true)
	Handle(errors.New("hello 42"))
	SetEnabled(false)
	Handle(errors.New("not logged"))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "hello 42")
	assert.NotContains(t, string(data), "not logged")
}

func TestFilePath(t *testing.T) {
	t.Setenv("PHI_DEBUG_FILE", "")
	assert.Equal(t, "phi-debug.log", FilePath())
	t.Setenv("PHI_DEBUG_FILE", filepath.Join(t.TempDir(), "x.log"))
	assert.Equal(t, os.Getenv("PHI_DEBUG_FILE"), FilePath())
}

func TestDumpRunesErrorUsesRuneIndexes(t *testing.T) {
	saveState(t)
	SetEnabled(true)

	err := DumpRunesError("text", "a界b")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "[0] U+0061")
	assert.Contains(t, err.Error(), "[1] U+754C")
	assert.Contains(t, err.Error(), "[2] U+0062")
	assert.NotContains(t, err.Error(), "[4] U+0062")
}
