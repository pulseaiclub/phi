package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/tui/controller"
	"github.com/pulseaiclub/phi/internal/util/gitx"
)

func TestBranchCommandRegistersSlash(t *testing.T) {
	r := NewCommandRegistry()
	b := NewBranchCommands(controller.NewBus(nil), "", &stubBuiltinComposer{}, &stubHost{})
	b.Register(r)

	assert.Equal(t, "/branch ", r.LookupInsert("branch"))
	assert.True(t, r.DispatchSlash("/branch", NewContext(controller.NewBus(nil))))
}

func TestBranchShowOpensOverlayWithRows(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "fix/x")
	gitRun(t, dir, "checkout", "fix/x")
	comp := &stubBuiltinComposer{}
	b := NewBranchCommands(controller.NewBus(nil), dir, comp, nil)

	b.Show()

	assert.ElementsMatch(t, []string{"main", "fix/x"}, branchNames(comp.branchItems))
	assert.Equal(t, []string{"fix/x"}, comp.branchRecent, "reflog order reaches the picker")
	assert.NotNil(t, comp.branchAccept, "accept must reach the switch path")
	assert.NotNil(t, comp.branchDelete, "the picker owns the branch delete path")
}

func TestBranchRefusesOutsideGitWorktree(t *testing.T) {
	dir := t.TempDir()
	bus := controller.NewBus(nil)
	comp := &stubBuiltinComposer{}
	b := NewBranchCommands(bus, dir, comp, nil)

	b.Run(nil)

	assert.Nil(t, comp.branchAccept, "branch listing must not reach the picker outside a Git worktree")
	assert.Equal(t, "Branch is only available inside a Git repository", drainToast(t, bus))
}

func TestBranchMutationRefusesOutsideGitWorktree(t *testing.T) {
	dir := t.TempDir()
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"new-work"})

	assert.Equal(t, "Branch is only available inside a Git repository", drainToast(t, bus))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "branch creation must not run outside a Git worktree")
}

func TestRunWithNameCreatesMissingBranch(t *testing.T) {
	dir := branchRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"new-work"})
	waitFor(t, bus, "Created new-work")

	branches := repoBranches(t, dir)
	assert.True(t, branchBy(t, branches, "new-work").Current, "the new branch is checked out")
	assert.ElementsMatch(t, []string{"main", "new-work"}, branchNames(branches))
}

func TestRunWithNameSwitchesExistingBranch(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "fix/x")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"fix/x"})
	waitFor(t, bus, "Switched to fix/x")

	branches := repoBranches(t, dir)
	assert.True(t, branchBy(t, branches, "fix/x").Current)
	assert.ElementsMatch(t, []string{"main", "fix/x"}, branchNames(branches), "no branch was created")
}

func TestRunWithRemoteNameChecksOutItsLocalBranch(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "update-ref", "refs/remotes/origin/feat", "HEAD")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	// The row id lands on the local "feat", which is what git creates as a
	// tracking branch.
	b.Run([]string{"origin/feat"})
	waitFor(t, bus, "Switched to feat")
	assert.True(t, branchBy(t, repoBranches(t, dir), "feat").Current)

	b.Run([]string{"feat"})
	waitFor(t, bus, "Already on feat")
}

func TestRunRejectsOptionLikeNames(t *testing.T) {
	dir := branchRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"--detach"})

	assert.Contains(t, drainToast(t, bus), "Not a branch name")
	assert.ElementsMatch(t, []string{"main"}, branchNames(repoBranches(t, dir)))
}

func TestRunWithTooManyArgumentsToastsUsage(t *testing.T) {
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, "", nil, nil)

	b.Run([]string{"a", "b", "c"})

	assert.Contains(t, drainToast(t, bus), "Usage: /branch [name] [base]")
}

func TestRunWithBaseCreatesFromIt(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "release-2.4")
	gitRun(t, dir, "checkout", "release-2.4")
	gitRun(t, dir, "commit", "--allow-empty", "-m", "release work")
	gitRun(t, dir, "checkout", "main")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"fix-token", "release-2.4"})
	waitFor(t, bus, "Created fix-token from release-2.4")

	created := branchBy(t, repoBranches(t, dir), "fix-token")
	assert.True(t, created.Current)
	assert.Equal(t, "release work", created.Subject, "created at base, not HEAD")
}

func TestRunWithLocalOnlyBaseStaysRemote(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "checkout", "-b", "base-work")
	gitRun(t, dir, "commit", "--allow-empty", "-m", "remote work")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/release-2.4", "HEAD")
	gitRun(t, dir, "checkout", "main")
	gitRun(t, dir, "branch", "-D", "base-work")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	// A short name resolves to the only side that has it; the exact remote row
	// already names the ref git needs.
	b.Run([]string{"one", "release-2.4"})
	waitFor(t, bus, "Created one")
	b.Run([]string{"two", "origin/release-2.4"})
	waitFor(t, bus, "Created two")

	branches := repoBranches(t, dir)
	assert.Equal(t, "remote work", branchBy(t, branches, "one").Subject)
	assert.Equal(t, "remote work", branchBy(t, branches, "two").Subject)
}

func TestRunWithUnknownBaseToastsInstead(t *testing.T) {
	dir := branchRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"fix-token", "relase-2.4"})

	assert.Contains(t, drainToast(t, bus), `No branch "relase-2.4"`)
	assert.ElementsMatch(t, []string{"main"}, branchNames(repoBranches(t, dir)),
		"a typo must not branch off HEAD by accident")
}

func TestCreateFromRejectsOptionLikeNames(t *testing.T) {
	dir := branchRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"--detach", "main"})
	assert.Contains(t, drainToast(t, bus), "Not a branch name")

	b.Run([]string{"fix-token", "--force"})
	assert.Contains(t, drainToast(t, bus), "Not a branch name")
	assert.ElementsMatch(t, []string{"main"}, branchNames(repoBranches(t, dir)))
}

func TestCreateFromRefusedWhileStreaming(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "release-2.4")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, &stubHost{stream: true})

	b.Run([]string{"fix-token", "release-2.4"})

	assert.Contains(t, drainToast(t, bus), "Cannot switch branches")
	assert.ElementsMatch(t, []string{"main", "release-2.4"}, branchNames(repoBranches(t, dir)),
		"a running reply must not be repointed at another branch")
}

func TestRunWithExistingNameLetsGitRefuse(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "release-2.4")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Run([]string{"main", "release-2.4"})

	// The error toast is what tells this apart from a plain switch to main.
	waitFor(t, bus, "already exists")
	assert.ElementsMatch(t, []string{"main", "release-2.4"}, branchNames(repoBranches(t, dir)))
}

func TestSwitchToRefusedDuringMergeOrRebase(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "other")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git", "rebase-merge"), 0o755))
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.SwitchTo("other")

	assert.Contains(t, drainToast(t, bus), "in-progress rebase")
	assert.True(t, branchBy(t, repoBranches(t, dir), "main").Current,
		"git will not let an unfinished rebase switch")
}

func TestBranchShowReportsGitFailure(t *testing.T) {
	dir := branchRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "packed-refs"), []byte("garbage\n"), 0o600))
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Show()

	assert.Contains(t, drainToast(t, bus), "packed-refs")
}

func TestBranchShowWithoutBranchesToasts(t *testing.T) {
	dir := emptyRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Show()

	assert.Contains(t, drainToast(t, bus), "commit something first")
}

func TestBranchShowIgnoresMissingReflog(t *testing.T) {
	dir := branchRepo(t)
	// An unborn HEAD lists the other branches but leaves git reflog with
	// nothing to read.
	gitRun(t, dir, "checkout", "--orphan", "fresh")
	comp := &stubBuiltinComposer{}
	b := NewBranchCommands(controller.NewBus(nil), dir, comp, nil)

	b.Show()

	assert.NotNil(t, comp.branchAccept, "row order must not gate switching")
	assert.ElementsMatch(t, []string{"main"}, branchNames(comp.branchItems))
	assert.Empty(t, comp.branchRecent)
}

func TestSwitchToReportsFailureAndSuccess(t *testing.T) {
	dir := branchRepo(t)
	writeBranchFile(t, dir, "conflict.txt", "base\n")
	gitRun(t, dir, "add", "conflict.txt")
	gitRun(t, dir, "commit", "-m", "base")
	gitRun(t, dir, "checkout", "-b", "target")
	writeBranchFile(t, dir, "conflict.txt", "target\n")
	gitRun(t, dir, "commit", "-am", "target side")
	gitRun(t, dir, "checkout", "main")
	writeBranchFile(t, dir, "conflict.txt", "dirty\n")

	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.SwitchTo("target")
	waitFor(t, bus, "commit or stash first")
	assert.True(t, branchBy(t, repoBranches(t, dir), "main").Current, "a failed switch stays put")

	gitRun(t, dir, "restore", "conflict.txt")
	b.SwitchTo("target")
	waitFor(t, bus, "Switched to target")
	assert.True(t, branchBy(t, repoBranches(t, dir), "target").Current)
}

func TestSwitchToRefusesToClaimAMoveWhenAlreadyThere(t *testing.T) {
	dir := branchRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.SwitchTo("main")

	// A real switch would answer "Switched to main", which would be a lie here.
	waitFor(t, bus, "Already on main")
}

func TestSwitchToRefusedWhileStreaming(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "target")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, &stubHost{stream: true})

	b.SwitchTo("target")

	assert.Contains(t, drainToast(t, bus), "Cannot switch branches")
	assert.True(t, branchBy(t, repoBranches(t, dir), "main").Current,
		"a running reply must not be repointed at another branch")
}

func TestDeleteRemovesTheChosenBranchAndRefreshesRows(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "fix/x")
	bus := controller.NewBus(nil)
	comp := &stubBuiltinComposer{}
	b := NewBranchCommands(bus, dir, comp, nil)

	b.Delete("fix/x")

	assert.Contains(t, drainToast(t, bus), "Deleted fix/x")
	assert.ElementsMatch(t, []string{"main"}, branchNames(comp.refreshedBranches),
		"the row is gone without reopening the picker")
	assert.ElementsMatch(t, []string{"main"}, branchNames(repoBranches(t, dir)))
}

func TestDeleteRefusesTheCheckedOutBranch(t *testing.T) {
	dir := branchRepo(t)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Delete("main")

	assert.Contains(t, drainToast(t, bus), "switch to another branch first")
	assert.Contains(t, branchNames(repoBranches(t, dir)), "main")
}

func TestDeleteRefusesRemoteTrackingBranches(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "feat")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/feat", "HEAD")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Delete("origin/feat")

	assert.Contains(t, drainToast(t, bus), "Cannot delete remote-tracking origin/feat")
	assert.ElementsMatch(t, []string{"feat", "main", "origin/feat"}, branchNames(repoBranches(t, dir)),
		"the local feat is a different branch")
}

func TestDeleteReportsGitRefusal(t *testing.T) {
	dir := branchRepo(t)
	worktree := filepath.Join(t.TempDir(), "other")
	gitRun(t, dir, "worktree", "add", "-b", "occupied", worktree)
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, nil)

	b.Delete("occupied")

	assert.Contains(t, drainToast(t, bus), "used by worktree")
	assert.Contains(t, branchNames(repoBranches(t, dir)), "occupied")
}

func TestDeleteRefusedWhileStreaming(t *testing.T) {
	dir := branchRepo(t)
	gitRun(t, dir, "branch", "fix/x")
	bus := controller.NewBus(nil)
	b := NewBranchCommands(bus, dir, nil, &stubHost{stream: true})

	b.Delete("fix/x")

	assert.Contains(t, drainToast(t, bus), "Cannot delete a branch")
	assert.Contains(t, branchNames(repoBranches(t, dir)), "fix/x")
}

// branchRepo builds a throwaway repo with one commit on main. The
// remote.origin refspec is declared up front so remote-tracking refs resolve
// as they do after a fetch.
func branchRepo(t *testing.T) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-b", "main")
	gitRun(t, dir, "config", "user.email", "phi@example.com")
	gitRun(t, dir, "config", "user.name", "phi tests")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	gitRun(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	gitRun(t, dir, "commit", "--allow-empty", "-m", "init")
	return dir
}

// emptyRepo has no commits, so it lists no branches at all.
func emptyRepo(t *testing.T) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-b", "main")
	return dir
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=phi tests", "GIT_AUTHOR_EMAIL=phi@example.com",
		"GIT_COMMITTER_NAME=phi tests", "GIT_COMMITTER_EMAIL=phi@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

func repoBranches(t *testing.T, dir string) []gitx.Branch {
	t.Helper()
	branches, err := gitx.Branches(t.Context(), dir)
	require.NoError(t, err)
	return branches
}

func branchBy(t *testing.T, branches []gitx.Branch, name string) gitx.Branch {
	t.Helper()
	for _, b := range branches {
		if b.Name == name {
			return b
		}
	}
	require.FailNow(t, "branch not listed", name)
	return gitx.Branch{}
}

func writeBranchFile(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
}

func branchNames(branches []gitx.Branch) []string {
	names := make([]string, 0, len(branches))
	for _, b := range branches {
		names = append(names, b.Name)
	}
	return names
}

// waitFor drains the bus until a toast containing want shows up. The checkout
// runs on a goroutine, so the message is not there the instant SwitchTo returns.
func waitFor(t *testing.T, bus *controller.Bus, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range bus.Drain() {
			if msg, ok := m.(controller.ToastMsg); ok && strings.Contains(msg.Message, want) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	require.FailNow(t, "no toast containing", want)
}
