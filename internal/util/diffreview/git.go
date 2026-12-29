package diffreview

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pulseaiclub/phi/internal/util/gitx"
)

const untrackedDiffWorkers = 8

// GitRequestArgv is the git command that produces a unified diff for a
// request. Paths always land behind `--` and stay literal pathspecs.
func GitRequestArgv(request DiffRequest) []string {
	argv := []string{"git", "--literal-pathspecs", "-c", "color.ui=never"}
	switch request.Mode {
	case DiffStaged:
		argv = append(argv, "diff", "--staged")
	case DiffLast:
		// show keeps the commit preamble and works for a root commit, where a
		// `HEAD^` range has no parent to compare against.
		revision := "HEAD"
		if request.LastRevision > 1 {
			revision = fmt.Sprintf("HEAD~%d", request.LastRevision-1)
		}
		argv = append(argv, "show", "--pretty=medium", "-p", revision)
	default:
		argv = append(argv, "diff", "HEAD")
	}
	return appendPaths(argv, request.Paths)
}

func appendPaths(argv, paths []string) []string {
	if len(paths) == 0 {
		return argv
	}
	return append(append(argv, "--"), paths...)
}

// LoadRequest produces the unified diff for a typed review request. Errors are
// formatted via gitx.FormatError so the status bar sees one line plus a hint.
func LoadRequest(ctx context.Context, cwd string, request DiffRequest) (string, error) {
	if request.Mode == DiffLocal {
		return loadLocal(ctx, cwd, request.Paths)
	}
	argv := GitRequestArgv(request)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // fixed argv, literal pathspecs
	if cwd != "" {
		cmd.Dir = cwd
	}
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err == nil || looksLikeDiff(text) {
		return text, nil
	}
	return "", gitx.FormatError(argv, text, err)
}

// loadLocal assembles every uncommitted change, so `local` shows the same set
// as the changed-files picker: staged, unstaged, untracked, and deleted files.
// One `git diff HEAD` covers every tracked file in a single call; untracked
// files need their own no-index diff, because git diff never reports them.
func loadLocal(ctx context.Context, cwd string, paths []string) (string, error) {
	root, changes, err := gitx.ChangedFiles(ctx, cwd)
	if err != nil {
		return "", err
	}
	paths, err = rebasePaths(cwd, root, paths)
	if err != nil {
		return "", err
	}

	hasHead := hasHead(ctx, root)
	var b strings.Builder
	if hasHead {
		text, err := loadTracked(ctx, root, paths)
		if err != nil {
			return "", err
		}
		b.WriteString(text)
		changes = untrackedChanges(changes, paths)
	} else {
		// With no HEAD, `git diff --cached` only describes the index. Loading
		// status entries from disk also captures an AM file's final worktree
		// content, which is what `local` promises to review.
		changes = filteredChanges(changes, paths)
	}

	text, err := loadChanges(ctx, root, changes)
	if err != nil {
		return "", err
	}
	b.WriteString(text)
	return b.String(), nil
}

func loadChanges(ctx context.Context, root string, changes []gitx.Change) (string, error) {
	if len(changes) == 0 {
		return "", nil
	}
	results := make([]string, len(changes))
	jobs := make(chan int)
	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	workers := min(untrackedDiffWorkers, len(changes))
	for range workers {
		wg.Go(func() {
			for i := range jobs {
				text, err := LoadChange(ctx, root, changes[i])
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					continue
				}
				results[i] = text
			}
		})
	}
	for i := range changes {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-errCh:
		return "", err
	default:
	}
	var b strings.Builder
	for _, text := range results {
		b.WriteString(text)
	}
	return b.String(), nil
}

// loadTracked diffs every tracked path against HEAD in one call. The caller
// handles a repository with no commit by loading status entries from disk.
func loadTracked(ctx context.Context, root string, paths []string) (string, error) {
	argv := appendPaths([]string{"git", "--literal-pathspecs", "-c", "color.ui=never", "diff", "HEAD"}, paths)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // fixed argv, literal pathspecs
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err == nil || looksLikeDiff(text) {
		return text, nil
	}
	return "", gitx.FormatError(argv, text, err)
}

// hasHead reports whether the repository has at least one commit.
func hasHead(ctx context.Context, root string) bool {
	ctx, cancel := context.WithTimeout(ctx, diffTrackTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", "HEAD") //nolint:gosec // fixed argv
	cmd.Dir = root
	return cmd.Run() == nil
}

// untrackedChanges keeps the untracked files among changes, honoring the path
// filter so a whole-repo status read still scopes to what was asked for.
func filteredChanges(changes []gitx.Change, paths []string) []gitx.Change {
	kept := make([]gitx.Change, 0, len(changes))
	for _, change := range changes {
		if matchesPath(change.Path, paths) {
			kept = append(kept, change)
		}
	}
	return kept
}

func untrackedChanges(changes []gitx.Change, paths []string) []gitx.Change {
	kept := make([]gitx.Change, 0, len(changes))
	for _, change := range changes {
		if change.Status == '?' && matchesPath(change.Path, paths) {
			kept = append(kept, change)
		}
	}
	return kept
}

func matchesPath(path string, paths []string) bool {
	if len(paths) == 0 {
		return true
	}
	for _, wanted := range paths {
		wanted = strings.TrimSuffix(filepath.ToSlash(wanted), "/")
		if wanted == "" || wanted == "." {
			return true
		}
		if path == wanted || strings.HasPrefix(path, wanted+"/") {
			return true
		}
	}
	return false
}

// rebasePaths rewrites paths typed relative to cwd into repository-root
// pathspecs, because status entries and the tracked diff run at the root.
func rebasePaths(cwd, root string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	base := cwd
	if base == "" {
		base = root
	}
	baseAbs, err := canonicalPath(base)
	if err != nil {
		return nil, fmt.Errorf("resolve diff base %q: %w", base, err)
	}
	rootAbs, err := canonicalPath(root)
	if err != nil {
		return nil, fmt.Errorf("resolve repository root %q: %w", root, err)
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(baseAbs, p)
		}
		rel, err := filepath.Rel(rootAbs, abs)
		if err != nil {
			return nil, fmt.Errorf("rebase diff path %q: %w", p, err)
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("diff path %q is outside repository %s", p, root)
		}
		if rel == "." {
			out = append(out, ".")
			continue
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

// canonicalPath makes absolute path comparisons stable when one side came from
// git and the other from the caller's cwd across symlinks such as /var.
func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}

// EmptyNoteForRequest explains an empty diff. Untracked files never appear in
// `git diff` output, which is the usual reason a reviewer sees nothing.
func EmptyNoteForRequest(cwd string, request DiffRequest) string {
	for _, path := range request.Paths {
		if !tracked(cwd, path) && pathExistsOnDisk(cwd, path) {
			return fmt.Sprintf(
				"%s is untracked — git diff does not show it; run git add -N %s, then /diff staged",
				path, path,
			)
		}
	}
	if len(request.Paths) > 0 {
		return fmt.Sprintf("No changes in %s.", strings.Join(request.Paths, " "))
	}
	switch request.Mode {
	case DiffStaged:
		return "No staged changes. The index matches HEAD; untracked files are not shown."
	case DiffLast:
		if request.LastRevision > 1 {
			return fmt.Sprintf("Commit %d has no changes to show.", request.LastRevision)
		}
		return "Last commit has no changes to show."
	default:
		return "No uncommitted changes. Untracked files show up here once they exist on disk."
	}
}

func tracked(cwd, path string) bool {
	// Bounded: this runs while the overlay opens, and a stuck git must not take
	// the UI with it.
	ctx, cancel := context.WithTimeout(context.Background(), diffTrackTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-files", "--error-unmatch", "--", path) //nolint:gosec // fixed argv
	if cwd != "" {
		cmd.Dir = cwd
	}
	return cmd.Run() == nil
}

// pathExistsOnDisk reports whether path exists under cwd. Deleted files are
// deliberately allowed to fail this check: the untracked hint must not fire
// for a path that git still tracks.
func pathExistsOnDisk(cwd, path string) bool {
	if cwd != "" && !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	_, err := os.Stat(path)
	return err == nil
}

func looksLikeDiff(text string) bool {
	return strings.Contains(text, "\ndiff --git ") || strings.HasPrefix(text, "diff --git ") ||
		strings.HasPrefix(text, "commit ")
}
