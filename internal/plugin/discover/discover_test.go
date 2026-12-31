package discover

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writePlugin(t *testing.T, root, name, entry string) {
	t.Helper()
	dir := filepath.Join(root, name, "src", name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "init.lua"), []byte(entry), 0o644))
}

func TestDiscoverEnumeratesPackagesWithEntries(t *testing.T) {
	root := t.TempDir()
	writePlugin(t, root, "hello", `return { id = "hello", api = 1 }`)
	writePlugin(t, root, "ollama", `return { id = "ollama", api = 1 }`)
	// sdk/ is the shared library: its module lives under src/plugin, so it has
	// no src/sdk entry and is not a package.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sdk", "src", "plugin"), 0o755))
	// An entry-less directory and stray files are not packages either.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "wip"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644))

	packages, err := Discover(root)
	require.NoError(t, err)
	assert.Equal(t, []Package{{Name: "hello", Root: "hello"}, {Name: "ollama", Root: "ollama"}}, packages)
}

func TestDiscoverMissingRoot(t *testing.T) {
	packages, err := Discover(filepath.Join(t.TempDir(), "absent"))
	require.NoError(t, err)
	assert.Empty(t, packages)
}
