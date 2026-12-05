package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLanguageIDMapping(t *testing.T) {
	t.Parallel()
	var ts ServerDef
	for _, def := range DefaultServers {
		if def.Name == "typescript-language-server" {
			ts = def
		}
	}
	require.NotEmpty(t, ts.Name, "the registry keeps the typescript server")
	for file, want := range map[string]string{
		"a.ts": "typescript", "a.tsx": "typescriptreact",
		"a.jsx": "javascriptreact", "a.js": "javascript",
		"a.mjs": "javascript",
	} {
		assert.Equal(t, want, ts.LanguageID(file), "LanguageID(%q)", file)
	}

	gopls := ServerDef{Name: "gopls", DefaultLang: "go"}
	assert.Equal(t, "go", gopls.LanguageID("any/thing.go"), "the default language id applies unmapped extensions")
}

func TestRegistryIntegrity(t *testing.T) {
	t.Parallel()
	require.NotEmpty(t, DefaultServers, "the registry ships known servers")
	seen := map[string]bool{}
	for _, def := range DefaultServers {
		assert.NotEmpty(t, def.Name, "every server is named")
		assert.NotEmpty(t, def.Cmd, "every server has a command")
		assert.NotEmpty(t, def.Exts, "every server claims extensions")
		assert.NotEmpty(t, def.DefaultLang, "every server can label didOpen")
		assert.False(t, seen[def.Name], "server %s registered twice", def.Name)
		seen[def.Name] = true
	}

	// Several servers may claim one extension on purpose: registry order is
	// precedence (pyright beats pylsp for .py when both are installed).
	m := newManager(t.TempDir(), DefaultServers)
	require.Greater(t, len(m.registryFor("x.py")), 1, "python keeps a fallback server")
}

func TestRegistryFor(t *testing.T) {
	t.Parallel()
	m := newManager(t.TempDir(), DefaultServers)
	got := m.registryFor("main.GO")
	require.Len(t, got, 1, "extension lookups are case-insensitive")
	assert.Equal(t, "gopls", got[0].Name)

	assert.Empty(t, m.registryFor("notes.txt"), "unclaimed extensions resolve to nothing")
}

// lookPathIn finds executables in the extra dirs, not just PATH.
func TestLookPathInExtraDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	name := "fake-server-bin"
	if runtime.GOOS == "windows" {
		// LookPath only considers PATHEXT-suffixed names on Windows.
		name += ".exe"
	}
	bin := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))

	got, ok := lookPathIn(name, []string{dir})
	require.True(t, ok)
	assert.Equal(t, bin, got)

	_, ok = lookPathIn("definitely-not-installed-anywhere", []string{dir})
	assert.False(t, ok)
}

// An already-absolute command is accepted as-is and never re-resolved.
func TestLookPathInAbsolute(t *testing.T) {
	t.Parallel()
	abs := "/bin/sh"
	if runtime.GOOS == "windows" {
		abs = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	}
	_, ok := lookPathIn(abs, nil)
	assert.True(t, ok, "absolute executables need no search dirs")

	_, ok = lookPathIn("/no/such/binary", nil)
	assert.False(t, ok)
}

// resolve returns a definition whose command starts with the resolved binary.
func TestServerDefResolve(t *testing.T) {
	t.Parallel()
	def := ServerDef{Name: "sh", Cmd: []string{"sh"}, Exts: []string{".sh"}, DefaultLang: "shell"}
	resolved, ok := def.resolve()
	require.True(t, ok)
	assert.NotEqual(t, "sh", resolved.Cmd[0], "the resolved command names the binary, not the PATH lookup")
	assert.Equal(t, def.Name, resolved.Name, "everything else survives the copy")
	assert.Equal(t, def.Exts, resolved.Exts)

	missing := ServerDef{Name: "nope", Cmd: []string{"phi-lsp-definitely-not-installed"}}
	_, ok = missing.resolve()
	assert.False(t, ok)
}
