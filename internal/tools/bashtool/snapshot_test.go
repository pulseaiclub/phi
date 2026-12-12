package bashtool

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// resetSnapshot clears the process-wide snapshot state so tests that change
// HOME/SHELL start from a fresh capture.
func resetSnapshot(t *testing.T) {
	t.Helper()
	snapMu.Lock()
	defer snapMu.Unlock()
	snapCache = nil
	snapCaptureFailed = false
	snapRefreshFailed = false
}

func requireCapturableShell(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("login shell snapshot is unix-only")
	}
	path, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", path)
	return home
}

func childEnvValue(t *testing.T, key string) string {
	t.Helper()
	for _, kv := range childEnv() {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

func TestParseEnvOutput(t *testing.T) {
	env := parseEnvOutput(strings.Join([]string{
		"HOME=/Users/demo",
		"MULTI=line one",
		"line two",
		"line three",
		"PATH=/bin:/usr/bin",
		"PWD=/capture/cwd",
		"SHLVL=2",
		"_=/usr/bin/env",
		"BASH_ENV=/tmp/evil",
		"ENV=/tmp/evil2",
		"PLAIN=",
		"",
	}, "\n"))
	require.Equal(t, []string{
		"HOME=/Users/demo",
		"MULTI=line one\nline two\nline three",
		"PATH=/bin:/usr/bin",
		"PLAIN=",
	}, env)
}

func TestParseEnvOutputContinuationWithoutEntry(t *testing.T) {
	// Leading lines without '=' have no entry to continue; they are dropped.
	env := parseEnvOutput("not-a-var\nKEY=1")
	require.Equal(t, []string{"KEY=1"}, env)
}

// writeLoginRC writes the fixture in the layout real machines use: bash login
// shells read only .bash_profile, which sources .bashrc — a bare .bashrc
// would never load.
func writeLoginRC(t *testing.T, home, rc, content string) string {
	t.Helper()
	writeRC(t, home, ".bash_profile", ". \"$HOME/.bashrc\"\n")
	return writeRC(t, home, rc, content)
}

func TestChildEnvCapturesLoginShell(t *testing.T) {
	home := requireCapturableShell(t)
	resetSnapshot(t)
	rc := writeLoginRC(t, home, ".bashrc", "export PHI_SNAP_TEST=alpha\n")

	cmd, err := buildShellCommand(t.Context(), "printenv PHI_SNAP_TEST")
	require.NoError(t, err)
	out, err := cmd.Output()
	require.NoError(t, err)
	require.Equal(t, "alpha", strings.TrimSpace(string(out)))
	require.Contains(t, childEnvValue(t, "PHI_SNAP_TEST"), "alpha")
	require.FileExists(t, rc)
}

func TestChildEnvRecapturesOnRCChange(t *testing.T) {
	home := requireCapturableShell(t)
	resetSnapshot(t)
	writeLoginRC(t, home, ".bashrc", "export PHI_SNAP_TEST=alpha\n")
	require.Equal(t, "alpha", childEnvValue(t, "PHI_SNAP_TEST"))

	// Rewrite the rc with a new value and an older, distinct mtime so the
	// fingerprint change is deterministic across filesystems with coarse
	// timestamps.
	rc := writeRC(t, home, ".bashrc", "export PHI_SNAP_TEST=beta\n")
	newer := time.Now().Add(2 * time.Minute)
	require.NoError(t, os.Chtimes(rc, newer, newer))
	require.Equal(t, "beta", childEnvValue(t, "PHI_SNAP_TEST"))
}

func TestChildEnvFallsBackWithoutLoginShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("login shell snapshot is unix-only")
	}
	resetSnapshot(t)
	t.Setenv("SHELL", "/phi-no-such-shell")

	require.Equal(t, shellEnv(), childEnv())
}

// writeRC writes an rc file into home and returns its path.
func writeRC(t *testing.T, home, name, content string) string {
	t.Helper()
	path := home + "/" + name
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}
