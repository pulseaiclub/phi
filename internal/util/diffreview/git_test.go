package diffreview

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	runGit(t, dir, "git", "init", "--template=")
	runGit(t, dir, "git", "config", "user.email", "t@t")
	runGit(t, dir, "git", "config", "user.name", "t")
	// Windows CI often sets autocrlf=true, which makes git print an LF/CRLF
	// warning on stderr; LoadRequest merges stderr into the diff text.
	runGit(t, dir, "git", "config", "core.autocrlf", "false")
	// Windows defaults to false because NTFS has no executable bit. Pinning it
	// keeps mode-change tests portable instead of windows-only skips.
	runGit(t, dir, "git", "config", "core.fileMode", "false")
	// Keep C-quoting on, so tests exercise the quoted header any non-ascii path
	// produces instead of silently depending on the runner's global config.
	runGit(t, dir, "git", "config", "core.quotePath", "true")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(
		os.Environ(),
		"GIT_AUTHOR_NAME=t",
		"GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@t",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "Operation not permitted") {
			t.Skipf("sandbox blocked git: %s", out)
		}
		require.NoError(t, err, string(out))
	}
}

// commitAll stages everything and commits with a fixed message.
func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	runGit(t, dir, "git", "add", "-A")
	runGit(t, dir, "git", "commit", "-m", message)
}

func TestGitRequestArgv(t *testing.T) {
	assert.Equal(t, []string{"git", "--literal-pathspecs", "-c", "color.ui=never", "diff", "HEAD"},
		GitRequestArgv(DiffRequest{Mode: DiffLocal}))
	assert.Equal(t, []string{"git", "--literal-pathspecs", "-c", "color.ui=never", "diff", "--staged"},
		GitRequestArgv(DiffRequest{Mode: DiffStaged}))
	assert.Equal(
		t,
		[]string{"git", "--literal-pathspecs", "-c", "color.ui=never", "show", "--pretty=medium", "-p", "HEAD"},
		GitRequestArgv(DiffRequest{Mode: DiffLast}),
	)
	assert.Equal(
		t,
		[]string{"git", "--literal-pathspecs", "-c", "color.ui=never", "show", "--pretty=medium", "-p", "HEAD~1"},
		GitRequestArgv(DiffRequest{Mode: DiffLast, LastRevision: 2}),
	)
	assert.Equal(
		t,
		[]string{"git", "--literal-pathspecs", "-c", "color.ui=never", "show", "--pretty=medium", "-p", "HEAD~2"},
		GitRequestArgv(DiffRequest{Mode: DiffLast, LastRevision: 3}),
	)
	// Paths are literal pathspecs: a file named like a branch must not become
	// a revision.
	assert.Equal(t, []string{"git", "--literal-pathspecs", "-c", "color.ui=never", "diff", "HEAD", "--", "main"},
		GitRequestArgv(DiffRequest{Mode: DiffLocal, Paths: []string{"main"}}))
}

func TestLoadRequestLocalIncludesTrackedAndUntracked(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("old\n"), 0o644))
	commitAll(t, dir, "init")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("new\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fresh.txt"), []byte("fresh\n"), 0o644))

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal})
	require.NoError(t, err)
	// `local` is the picker's file set rendered as one diff: modified and
	// untracked files both show up.
	assert.Contains(t, text, "-old")
	assert.Contains(t, text, "+new")
	assert.Contains(t, text, "fresh.txt")
	_, err = Parse(text)
	require.NoError(t, err)
}

func TestLoadRequestStaged(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("base\n"), 0o644))
	commitAll(t, dir, "init")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("staged\n"), 0o644))
	runGit(t, dir, "git", "add", "a.txt")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("worktree\n"), 0o644))

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffStaged})
	require.NoError(t, err)
	assert.Contains(t, text, "+staged")
	assert.NotContains(t, text, "+worktree")

	// Local compares the working tree against HEAD, so it shows the staged and
	// unstaged edits as one change — the picker's file set, rendered whole.
	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal})
	require.NoError(t, err)
	assert.Contains(t, text, "-base")
	assert.Contains(t, text, "+worktree")
}

func TestLoadRequestLast(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644))
	commitAll(t, dir, "first")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644))
	commitAll(t, dir, "second")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("three\n"), 0o644))
	commitAll(t, dir, "third")

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLast, LastRevision: 2})
	require.NoError(t, err)
	assert.Contains(t, text, "-one")
	assert.Contains(t, text, "+two")
	assert.Contains(t, text, "second")
	assert.NotContains(t, text, "third")
	_, err = Parse(text)
	require.NoError(t, err)

	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLast})
	require.NoError(t, err)
	assert.Contains(t, text, "+three")
	assert.Contains(t, text, "third", "the commit preamble names the commit")
	_, err = Parse(text)
	require.NoError(t, err)

	// Paths narrow the commit to one file.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0o644))
	commitAll(t, dir, "fourth")
	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLast, Paths: []string{"a.txt"}})
	require.NoError(t, err)
	assert.NotContains(t, text, "b/b.txt")
}

// A repository with no commit yet still has local changes: the index is
// compared against the empty tree instead of a HEAD that does not exist.
func TestLoadRequestLocalBeforeFirstCommit(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("staged\n"), 0o644))
	runGit(t, dir, "git", "add", "a.txt")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("worktree\n"), 0o644))

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal})
	require.NoError(t, err)
	assert.Contains(t, text, "+worktree")
	assert.NotContains(t, text, "+staged")

	for _, path := range []string{".", "./a.txt"} {
		text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{path}})
		require.NoError(t, err, path)
		assert.Contains(t, text, "+worktree", path)
	}
}

// A repository without a parent commit still has a "last commit": show works
// where a HEAD^ range would fail.
func TestLoadRequestLastOnRootCommit(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("only\n"), 0o644))
	commitAll(t, dir, "root")

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLast})
	require.NoError(t, err)
	assert.Contains(t, text, "+only")
}

func TestLoadRequestLocalFromSubdirectory(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "root.txt"), []byte("root-old\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("a-old\n"), 0o644))
	commitAll(t, dir, "init")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "root.txt"), []byte("root-new\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("a-new\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "new.txt"), []byte("fresh\n"), 0o644))
	sub := filepath.Join(dir, "sub")

	text, err := LoadRequest(t.Context(), sub, DiffRequest{Mode: DiffLocal, Paths: []string{"a.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "+a-new")
	assert.NotContains(t, text, "root.txt")
	assert.NotContains(t, text, "fresh")

	text, err = LoadRequest(t.Context(), sub, DiffRequest{Mode: DiffLocal, Paths: []string{"."}})
	require.NoError(t, err)
	assert.Contains(t, text, "+a-new")
	assert.Contains(t, text, "fresh")
	assert.NotContains(t, text, "root.txt")

	text, err = LoadRequest(t.Context(), sub, DiffRequest{Mode: DiffLocal, Paths: []string{"./new.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "fresh")
	assert.NotContains(t, text, "a-new")
}

func TestLoadRequestNormalizesDotPaths(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("old\n"), 0o644))
	commitAll(t, dir, "init")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("new\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "new.txt"), []byte("fresh\n"), 0o644))

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"./new.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "fresh")
	assert.NotContains(t, text, "tracked.txt")

	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"."}})
	require.NoError(t, err)
	assert.Contains(t, text, "+new")
	assert.Contains(t, text, "fresh")
}

func TestLoadRequestDirectoryAndGlobPaths(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "new-dir", "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "new-dir", "a.txt"), []byte("a\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "new-dir", "sub", "b.txt"), []byte("b\n"), 0o644))
	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"new-dir"}})
	require.NoError(t, err)
	assert.Contains(t, text, "new-dir/a.txt")
	assert.Contains(t, text, "new-dir/sub/b.txt")
}

func TestLoadRequestManyUntrackedFiles(t *testing.T) {
	dir := newGitRepo(t)
	for i := range 205 {
		name := fmt.Sprintf("new-%03d.txt", i)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644))
	}
	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal})
	require.NoError(t, err)
	assert.Contains(t, text, "new-000.txt")
	assert.Contains(t, text, "new-204.txt")
}

func TestLoadRequestPathsStayLiteral(t *testing.T) {
	dir := newGitRepo(t)
	// [a].txt is a valid filename on every platform, but git reads it as a
	// glob matching a.txt unless literal pathspecs are enabled.
	names := []string{"a.txt", "b.txt", "c.txt", "[a].txt"}
	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("old\n"), 0o644))
	}
	commitAll(t, dir, "init")
	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("new\n"), 0o644))
	}

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"a.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "a/a.txt")
	assert.NotContains(t, text, "b/b.txt")
	assert.NotContains(t, text, "c/c.txt")

	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"[a].txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "a/[a].txt")
	assert.NotContains(t, text, "diff --git a/a.txt")

	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"a.txt", "b.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "a/a.txt")
	assert.Contains(t, text, "b/b.txt")
	assert.NotContains(t, text, "c/c.txt")
}

// Filtering a rename by either name is git's own pathspec behavior: the old
// name keeps the rename, the new name reads as an addition. Pin it so a future
// change does not "fix" it into something surprising.
func TestLoadRequestRenamePaths(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "old.txt"), []byte("a\nb\nc\n"), 0o644))
	commitAll(t, dir, "base")
	runGit(t, dir, "git", "mv", "old.txt", "new.txt")

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal})
	require.NoError(t, err)
	assert.Contains(t, text, "rename from old.txt")
	assert.Contains(t, text, "rename to new.txt")

	text, err = LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"new.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "new file mode")
}

// A deleted file is gone from disk, but its diff still has to load.
func TestLoadRequestDeletedPath(t *testing.T) {
	dir := newGitRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gone.txt"), []byte("old\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "kept.txt"), []byte("old\n"), 0o644))
	commitAll(t, dir, "init")
	require.NoError(t, os.Remove(filepath.Join(dir, "gone.txt")))

	text, err := LoadRequest(t.Context(), dir, DiffRequest{Mode: DiffLocal, Paths: []string{"gone.txt"}})
	require.NoError(t, err)
	assert.Contains(t, text, "deleted file mode")
	assert.NotContains(t, text, "kept.txt")
}

func TestLoadRequestMissingRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	_, err := LoadRequest(t.Context(), t.TempDir(), DiffRequest{Mode: DiffLocal})
	require.Error(t, err)
	// git answers with a warning plus the whole `git diff` usage dump; the status
	// bar gets the warning and the next step, not 4 KB of options.
	// The error comes from gitx.Root, which already adds the next step.
	assert.Contains(t, err.Error(), "not a git repository")
	assert.Contains(t, err.Error(), "this directory is not a git repository")
	assert.NotContains(t, err.Error(), "usage:")
	assert.NotContains(t, err.Error(), "\n")
	assert.Less(t, len(err.Error()), 300)
}

func TestEmptyNoteForRequest(t *testing.T) {
	assert.Contains(t, EmptyNoteForRequest("", DiffRequest{Mode: DiffLocal}), "No uncommitted changes")
	assert.Contains(t, EmptyNoteForRequest("", DiffRequest{Mode: DiffStaged}), "No staged changes")
	assert.Contains(t, EmptyNoteForRequest("", DiffRequest{Mode: DiffLast}), "Last commit has no changes")
	assert.Contains(t, EmptyNoteForRequest("", DiffRequest{
		Mode: DiffLocal, Paths: []string{"a.txt"},
	}), "No changes in a.txt")
}

func TestEmptyNoteForRequestUntracked(t *testing.T) {
	dir := newGitRepo(t)
	writeFile(t, dir, "tracked.txt")
	commitAll(t, dir, "init")
	writeFile(t, dir, "new.txt")

	note := EmptyNoteForRequest(dir, DiffRequest{Mode: DiffLocal, Paths: []string{"new.txt"}})
	assert.Contains(t, note, "new.txt is untracked")
	assert.Contains(t, note, "git add -N new.txt")
	assert.Contains(t, EmptyNoteForRequest(dir, DiffRequest{
		Mode: DiffLocal, Paths: []string{"tracked.txt"},
	}), "No changes in tracked.txt")
}
