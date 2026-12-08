package pathutil

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pulseaiclub/phi/internal/util/gitx"
)

// HomePath abbreviates the home directory without folding the remaining path.
func HomePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	home = filepath.ToSlash(filepath.Clean(home))
	path := filepath.ToSlash(p)
	if path == home {
		return "~"
	}
	prefix := strings.TrimSuffix(home, "/") + "/"
	if strings.HasPrefix(path, prefix) {
		return "~" + p[len(prefix)-1:]
	}
	return p
}

// ShortPath abbreviates a filesystem path for display.
func ShortPath(p string) string {
	p = HomePath(p)
	parts := strings.Split(p, string(filepath.Separator))
	if len(parts) <= 5 {
		return p
	}
	return strings.Join(parts[:2], string(filepath.Separator)) +
		string(filepath.Separator) + ".." + string(filepath.Separator) +
		strings.Join(parts[len(parts)-2:], string(filepath.Separator))
}

// GitBranch returns the current git branch of dir, or "" when unavailable.
func GitBranch(ctx context.Context, dir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "branch", "--show-current").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// PathWithBranch renders the short path plus the git branch, e.g. "~/repo (main)".
func PathWithBranch(dir string) string {
	return PathWithBranchContext(context.Background(), dir)
}

// PathWithBranchContext renders a path and branch without detaching git.
func PathWithBranchContext(ctx context.Context, dir string) string {
	label := ShortPath(dir)
	if branch := GitBranch(ctx, dir); branch != "" {
		label += " (" + branch + ")"
	}
	return label
}

// WatchBranch polls the git HEAD file for changes and calls onChange with
// the updated path+branch label whenever the branch switches (e.g. from
// another terminal). The poll interval defaults to one second.
func WatchBranch(dir string, onChange func(string)) {
	WatchBranchContext(context.Background(), dir, onChange)
}

// WatchBranchContext polls until the owning context is canceled.
func WatchBranchContext(ctx context.Context, dir string, onChange func(string)) {
	if dir == "" {
		return
	}
	go func() {
		newBranchWatch(ctx, dir, branchPollInterval).run(ctx, onChange)
	}()
}

type branchWatch struct {
	dir         string
	gitDir      string
	initialHead string
	interval    time.Duration
}

func newBranchWatch(ctx context.Context, dir string, interval time.Duration) *branchWatch {
	gitDir := gitx.GitDir(ctx, dir)
	if gitDir == "" {
		gitDir = filepath.Join(dir, ".git")
	}
	return &branchWatch{dir: dir, gitDir: gitDir, initialHead: branchState(gitDir), interval: interval}
}

func (b *branchWatch) run(ctx context.Context, onChange func(string)) {
	last := b.initialHead
	ticker := time.NewTicker(b.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if cur := branchState(b.gitDir); cur != last {
			last = cur
			onChange(PathWithBranchContext(ctx, b.dir))
		}
	}
}

func branchState(gitDir string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "missing"
	}
	return strings.TrimSpace(string(data))
}

const branchPollInterval = time.Second
