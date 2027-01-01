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
	writePluginFile(t, filepath.Join(source, recordFile), "not an install record")

	record, err := Install(t.Context(), root, source)
	require.NoError(t, err)
	assert.Equal(t, "example", record.ID)
	installed, err := Read(root, "example")
	require.NoError(t, err)
	assert.Equal(t, record, installed)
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

func TestRemoveRefusesReplacementWithCopiedRecord(t *testing.T) {
	root, source := t.TempDir(), t.TempDir()
	writeEntry(t, source, "example")
	record, err := Install(t.Context(), root, source)
	require.NoError(t, err)
	metadata, err := os.ReadFile(filepath.Join(record.Path, recordFile))
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(record.Path))
	entry := writeEntry(t, record.Path, record.ID)
	writePluginFile(t, filepath.Join(record.Path, recordFile), string(metadata))
	require.ErrorContains(t, Remove(root, record.ID), "not managed")
	assert.FileExists(t, entry)

	require.NoError(t, os.RemoveAll(record.Path))
	_, err = Install(t.Context(), root, source)
	require.NoError(t, err)
	require.NoError(t, Remove(root, record.ID))
}

func TestRemoveRefusesManualCopiesAndUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	entry := writeEntry(t, filepath.Join(root, "manual"), "manual")
	require.ErrorContains(t, Remove(root, "manual"), "not managed")
	require.Error(t, Remove(root, "../manual"))
	assert.FileExists(t, entry)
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
