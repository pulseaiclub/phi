// Login-shell environment snapshot.
//
// The bash tool used to inherit phi's own process environment. When phi is
// launched from an IDE or desktop launcher, that environment misses the
// user's login shell setup: PATH entries from nvm/Homebrew/pyenv, proxy
// vars, LANG. Commands like `go` or `node` then fail even though they work
// in the user's terminal.
//
// Fix: run the login shell once per process, capture its exported
// environment, and reuse it for every later `bash -c` call.
// Startup files load once instead of per command, and later calls stay
// fast because the child is still a plain `bash -c` with a cached env — no
// rc replay per call. A changed startup file (stat fingerprint) or a
// changed $SHELL forces a recapture, so rc edits take effect without
// restarting phi.
//
// Capture failures fall back to phi's own environment permanently: a broken
// login shell must not add a 5s stall to every bash call.

package bashtool

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// snapshotCaptureTimeout bounds the one-time login shell capture. The first
// bash call waits for it; a hung rc file must not hang phi for longer.
const snapshotCaptureTimeout = 5 * time.Second

// shellSnapshot is a captured login-shell environment plus the fingerprint
// of its inputs, so later calls can detect stale snapshots cheaply.
type shellSnapshot struct {
	env []string
	fp  string
}

var (
	snapMu            sync.Mutex
	snapCache         *shellSnapshot
	snapCaptureFailed bool // first capture failed: no snapshot, stop retrying
	snapRefreshFailed bool // recapture failed: keep serving the stale snapshot
)

// childEnv returns the environment for shell commands: the login shell's
// captured environment with phi's bin dir prepended to PATH. Falls back to
// phi's own environment when no snapshot is available.
func childEnv() []string {
	if env, ok := loginEnv(); ok {
		if dir, ok := binDir(); ok {
			return prependPathEntry(env, dir)
		}
		return env
	}
	return shellEnv()
}

// loginEnv returns the captured login shell environment, recapturing when
// the fingerprint changed. The mutex is held across capture: concurrent
// first calls serialize instead of spawning several login shells.
func loginEnv() ([]string, bool) {
	snapMu.Lock()
	defer snapMu.Unlock()
	fp := snapshotFingerprint()
	if snapCache != nil {
		if fp == snapCache.fp {
			return snapCache.env, true
		}
		// A startup file changed. Recapture; if that fails keep serving the
		// stale snapshot rather than falling back to phi's env mid-session.
		if !snapRefreshFailed {
			if env, err := captureLoginEnv(); err == nil {
				snapCache = &shellSnapshot{env: env, fp: fp}
				return env, true
			}
			snapRefreshFailed = true
		}
		return snapCache.env, true
	}
	if snapCaptureFailed {
		return nil, false
	}
	env, err := captureLoginEnv()
	if err != nil {
		snapCaptureFailed = true
		return nil, false
	}
	snapCache = &shellSnapshot{env: env, fp: fp}
	return env, true
}

// captureLoginEnv runs the user's login shell once and returns its exported
// environment. stdin is /dev/null so rc files that prompt get EOF instead of
// hanging the capture; stderr is dropped because interactive shells emit job
// control warnings without a tty.
func captureLoginEnv() ([]string, error) {
	shell := loginShellPath()
	if shell == "" {
		return nil, errors.New("no login shell")
	}
	ctx, cancel := context.WithTimeout(context.Background(), snapshotCaptureTimeout)
	defer cancel()
	//nolint:gosec // G204: the user's own login shell is the point of the capture
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "env")
	cmd.Stdin = nil
	detachCaptureTTY(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return parseEnvOutput(out.String()), nil
}

// snapshotExcludedVars lists keys left out of the snapshot: PWD/OLDPWD/SHLVL/_
// describe the capture shell (the child must not inherit its cwd state), and
// BASH_ENV/ENV would make the clean child re-source rc files on every call,
// defeating the snapshot.
var snapshotExcludedVars = map[string]bool{
	"PWD": true, "OLDPWD": true, "SHLVL": true, "_": true,
	"BASH_ENV": true, "ENV": true,
}

// parseEnvOutput parses `env` output. Values may contain newlines: a line
// without '=' continues the previous value.
func parseEnvOutput(out string) []string {
	var env []string
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			if n := len(env); n > 0 {
				env[n-1] += "\n" + line
			}
			continue
		}
		if snapshotExcludedVars[key] {
			continue
		}
		env = append(env, line)
	}
	return env
}

// loginShellPath returns the user's login shell, or "" when it cannot be
// determined. Windows has no login shell for the bash tool; the snapshot is
// skipped and the bash tool keeps its previous behavior.
func loginShellPath() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return passwdShell(os.Getuid())
}

// passwdShell reads /etc/passwd for uid. macOS desktop accounts live in
// Directory Services, not /etc/passwd; a miss returns "" and the snapshot
// is skipped.
func passwdShell(uid int) string {
	data, err := os.ReadFile("/etc/passwd") //nolint:gosec // G304: fixed system path
	if err != nil {
		return ""
	}
	want := strconv.Itoa(uid)
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) >= 7 && fields[2] == want {
			return fields[6]
		}
	}
	return ""
}

// snapshotFingerprint fingerprints the snapshot inputs: the login shell and
// the stat of every startup file. It runs per bash call; stats are cheap
// compared to the rc loads they save.
func snapshotFingerprint() string {
	shell := loginShellPath()
	var b strings.Builder
	b.WriteString(shell)
	b.WriteByte(0)
	for _, p := range snapshotRCFiles(shell) {
		b.WriteString(p)
		b.WriteByte(0)
		if st, err := os.Stat(p); err == nil {
			b.WriteString(strconv.FormatInt(st.Size(), 10))
			b.WriteByte(',')
			b.WriteString(strconv.FormatInt(st.ModTime().UnixNano(), 10))
		} else {
			b.WriteString("missing")
		}
		b.WriteByte(0)
	}
	return b.String()
}

// snapshotRCFiles lists the startup files that feed the snapshot, in the
// shell's own search order. zsh reads user files from ZDOTDIR when set.
func snapshotRCFiles(shell string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dir := home
	files := []string{".profile"}
	switch shellKind(shell) {
	case "bash":
		files = []string{".bash_profile", ".bashrc", ".bash_login", ".profile"}
	case "zsh":
		if zdot := os.Getenv("ZDOTDIR"); zdot != "" {
			dir = zdot
		}
		files = []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"}
	}
	paths := make([]string, 0, len(files)+1)
	for _, f := range files {
		paths = append(paths, filepath.Join(dir, f))
	}
	if shellKind(shell) == "bash" {
		if v := os.Getenv("BASH_ENV"); v != "" {
			paths = append(paths, v)
		}
	}
	return paths
}

// shellKind classifies a shell path. Only bash and zsh have known startup
// file sets; other shells fall back to ~/.profile.
func shellKind(path string) string {
	switch filepath.Base(path) {
	case "bash":
		return "bash"
	case "zsh":
		return "zsh"
	default:
		return "other"
	}
}
