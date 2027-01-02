package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/plugin/discover"
)

func TestInstallCopiesPluginWithoutLoadingLua(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "checkout-name")
	entry := writeEntry(t, source, "example")
	writePluginFile(t, filepath.Join(source, "assets", "sample.txt"), "asset")
	writePluginFile(t, filepath.Join(source, ".git", "config"), "git config")

	record, err := Install(t.Context(), root, source)
	require.NoError(t, err)
	assert.Equal(t, "example", record.ID)
	assert.NoFileExists(t, filepath.Join(record.Path, ".phi-install.json"))
	assert.NoFileExists(t, filepath.Join(root, ".phi-managed-example"))
	assert.NoDirExists(t, filepath.Join(record.Path, ".git"))
	asset, err := os.ReadFile(filepath.Join(record.Path, "assets", "sample.txt"))
	require.NoError(t, err)
	assert.Equal(t, "asset", string(asset))
	packages, err := discover.Discover(root)
	require.NoError(t, err)
	assert.Equal(t, []discover.Package{{Name: "example", Root: "example"}}, packages)

	writePluginFile(t, entry, "-- changed")
	_, err = Install(t.Context(), root, source)
	require.ErrorContains(t, err, "already exists")
	original, err := os.ReadFile(filepath.Join(record.Path, "src", "example", "init.lua"))
	require.NoError(t, err)
	assert.Equal(t, `error("must not load")`, string(original))

	require.NoError(t, Remove(root, "example"))
	assert.NoDirExists(t, record.Path)
	assert.FileExists(t, entry)
}

func TestInstallRejectsUnsafeOrAmbiguousTrees(t *testing.T) {
	for _, name := range []string{"symlink", "ambiguous", "reserved"} {
		t.Run(name, func(t *testing.T) {
			root, source := t.TempDir(), t.TempDir()
			switch name {
			case "symlink":
				entry := writeEntry(t, source, "example")
				if err := os.Symlink(entry, filepath.Join(source, "link")); err != nil {
					t.Skipf("create symlink: %v", err)
				}
			case "ambiguous":
				writeEntry(t, source, "alpha")
				writeEntry(t, source, "beta")
			case "reserved":
				writeEntry(t, source, "sdk")
			}
			_, err := Install(t.Context(), root, source)
			require.Error(t, err)
			entries, err := os.ReadDir(root)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestInstallRejectsDestinationWithinSource(t *testing.T) {
	source := t.TempDir()
	writeEntry(t, source, "example")
	t.Chdir(source)
	_, err := Install(t.Context(), "dest/plugins", ".")
	require.ErrorContains(t, err, "contains the install directory")
	assert.NoDirExists(t, "dest")
}

func TestRemoveManualCopyAndRejectsUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	entry := writeEntry(t, filepath.Join(root, "manual"), "manual")
	require.Error(t, Remove(root, "../manual"))
	assert.FileExists(t, entry)
	require.NoError(t, Remove(root, "manual"))
	assert.NoDirExists(t, filepath.Join(root, "manual"))
}

func TestRemoveRefusesSymlinkAndNonPluginDirectory(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "target")
	entry := writeEntry(t, target, "linked")
	if err := os.Symlink(target, filepath.Join(root, "linked")); err != nil {
		t.Skipf("create symlink: %v", err)
	}
	require.ErrorContains(t, Remove(root, "linked"), "not a directory")
	assert.FileExists(t, entry)

	other := filepath.Join(root, "other")
	require.NoError(t, os.Mkdir(other, 0o755))
	require.ErrorContains(t, Remove(root, "other"), "no entry file")
	assert.DirExists(t, other)
}

func writeEntry(t *testing.T, dir, id string) string {
	t.Helper()
	path := filepath.Join(dir, "src", id, "init.lua")
	writePluginFile(t, path, `error("must not load")`)
	return path
}

func writePluginFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}
