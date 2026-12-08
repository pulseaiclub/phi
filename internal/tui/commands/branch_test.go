package commands

import (
	"context"
	"errors"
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
	b := NewBranchCommands(t.Context(), controller.NewBus(nil), "", &stubBuiltinComposer{}, &stubHost{})
	b.Register(r)

	assert.Equal(t, "/branch ", r.LookupInsert("branch"))
	assert.True(t, r.DispatchSlash("/branch", NewContext(controller.NewBus(nil))))
}

func TestBranchShowOpensOverlayWithRows(t *testing.T) {
	branches := []gitx.Branch{{Name: "main", Current: true}, {Name: "fix/x"}}
	b := stubBranchCommands(branches)
	comp := &stubBuiltinComposer{}
	b.composer = comp

	b.Show()

	names := make([]string, 0, len(comp.branchItems))
	for _, item := range comp.branchItems {
		names = append(names, item.Name)
	}
	assert.Equal(t, []string{"main", "fix/x"}, names)
	assert.Equal(t, []string{"fix/x"}, comp.branchRecent, "reflog order reaches the picker")
	assert.NotNil(t, comp.branchAccept, "accept must reach the switch path")
	assert.NotNil(t, comp.branchDelete, "the picker owns the branch delete path")
}

func TestBranchRefusesOutsideGitWorktree(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	b.Dir = t.TempDir()
	called := false
	b.Branches = func(context.Context, string) ([]gitx.Branch, error) {
		called = true
		return nil, nil
	}

	b.Run(nil)

	assert.False(t, called, "branch listing must not run outside a Git worktree")
	assert.Equal(t, "Branch is only available inside a Git repository", drainToast(t, bus))
}

func TestBranchMutationRefusesOutsideGitWorktree(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	b.Dir = t.TempDir()
	called := false
	b.Create = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.Run([]string{"new-work"})

	assert.False(t, called, "branch creation must not run outside a Git worktree")
	assert.Equal(t, "Branch is only available inside a Git repository", drainToast(t, bus))
}

func TestRunWithNameCreatesMissingBranch(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	var created []string
	b.Create = func(_ context.Context, _, name string) error {
		created = append(created, name)
		return nil
	}

	b.Run([]string{"new-work"})
	waitFor(t, bus, "Created new-work")

	assert.Equal(t, []string{"new-work"}, created)
}

func TestRunWithNameSwitchesExistingBranch(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}, {Name: "fix/x"}})
	b.Bus = bus
	var switched []string
	b.Switch = func(_ context.Context, _, ref string) error {
		switched = append(switched, ref)
		return nil
	}
	created := false
	b.Create = func(context.Context, string, string) error {
		created = true
		return nil
	}

	b.Run([]string{"fix/x"})
	waitFor(t, bus, "Switched to fix/x")

	assert.Equal(t, []string{"fix/x"}, switched)
	assert.False(t, created)
}

func TestRunWithRemoteNameChecksOutItsLocalBranch(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{
		{Name: "main", Current: true},
		{Name: "origin/feat", Remote: true},
	})
	b.Bus = bus
	var switched []string
	b.Switch = func(_ context.Context, _, ref string) error {
		switched = append(switched, ref)
		return nil
	}

	// Both the row id and a typed origin/feat land on the local "feat", which is
	// what git creates as a tracking branch.
	b.Run([]string{"origin/feat"})
	waitFor(t, bus, "Switched to feat")
	b.Run([]string{"feat"})
	waitFor(t, bus, "Switched to feat")

	assert.Equal(t, []string{"feat", "feat"}, switched)
}

func TestRunRejectsOptionLikeNames(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	called := false
	b.Switch = func(context.Context, string, string) error {
		called = true
		return nil
	}
	b.Create = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.Run([]string{"--detach"})

	assert.False(t, called)
	assert.Contains(t, drainToast(t, bus), "Not a branch name")
}

func TestRunWithTooManyArgumentsToastsUsage(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands(nil)
	b.Bus = bus

	b.Run([]string{"a", "b", "c"})

	assert.Contains(t, drainToast(t, bus), "Usage: /branch [name] [base]")
}

func TestRunWithBaseCreatesFromIt(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}, {Name: "release-2.4"}})
	b.Bus = bus
	var name, base string
	b.CreateAt = func(_ context.Context, _, n, from string) error {
		name, base = n, from
		return nil
	}

	b.Run([]string{"fix-token", "release-2.4"})
	waitFor(t, bus, "Created fix-token from release-2.4")

	assert.Equal(t, "fix-token", name)
	assert.Equal(t, "release-2.4", base)
}

func TestRunWithLocalOnlyBaseStaysRemote(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{
		{Name: "main", Current: true},
		{Name: "origin/release-2.4", Remote: true},
	})
	b.Bus = bus
	var bases []string
	b.CreateAt = func(_ context.Context, _, _, from string) error {
		bases = append(bases, from)
		return nil
	}

	// A short name resolves to the only side that has it; the exact remote row
	// already names the ref git needs.
	b.Run([]string{"fix-token", "release-2.4"})
	waitFor(t, bus, "Created fix-token")
	b.Run([]string{"fix-token", "origin/release-2.4"})
	waitFor(t, bus, "Created fix-token")

	assert.Equal(t, []string{"origin/release-2.4", "origin/release-2.4"}, bases)
}

func TestRunWithUnknownBaseToastsInstead(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	called := false
	b.CreateAt = func(context.Context, string, string, string) error {
		called = true
		return nil
	}

	b.Run([]string{"fix-token", "relase-2.4"})

	assert.False(t, called, "a typo must not branch off HEAD by accident")
	assert.Contains(t, drainToast(t, bus), `No branch "relase-2.4"`)
}

func TestCreateFromRejectsOptionLikeNames(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	called := false
	b.CreateAt = func(context.Context, string, string, string) error {
		called = true
		return nil
	}

	b.Run([]string{"--detach", "main"})
	assert.False(t, called)
	assert.Contains(t, drainToast(t, bus), "Not a branch name")

	b.Run([]string{"fix-token", "--force"})
	assert.False(t, called)
	assert.Contains(t, drainToast(t, bus), "Not a branch name")
}

func TestCreateFromRefusedWhileStreaming(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}, {Name: "release-2.4"}})
	b.Bus = bus
	b.ui = &stubHost{stream: true}
	called := false
	b.CreateAt = func(context.Context, string, string, string) error {
		called = true
		return nil
	}

	b.Run([]string{"fix-token", "release-2.4"})

	assert.False(t, called, "a running reply must not be repointed at another branch")
	assert.Contains(t, drainToast(t, bus), "Cannot switch branches")
}

func TestRunWithExistingNameLetsGitRefuse(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}, {Name: "release-2.4"}})
	b.Bus = bus
	called := false
	b.CreateAt = func(context.Context, string, string, string) error {
		called = true
		return errors.New("git switch -c main: a branch named 'main' already exists")
	}

	b.Run([]string{"main", "release-2.4"})
	waitFor(t, bus, "already exists")

	assert.True(t, called, "no silent fallback to a plain switch")
}

func TestSwitchToRefusedDuringMergeOrRebase(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	b.Preflight = func(context.Context, string) (gitx.Status, error) {
		return gitx.Status{Dirty: 3, Op: "rebase"}, nil
	}
	called := false
	b.Switch = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.SwitchTo("other")

	assert.False(t, called, "git will not let an unfinished rebase switch")
	assert.Contains(t, drainToast(t, bus), "in-progress rebase")
}

func TestBranchShowReportsGitFailure(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands(nil)
	b.Bus = bus
	b.Branches = func(context.Context, string) ([]gitx.Branch, error) {
		return nil, errors.New("git for-each-ref: not a git repository")
	}

	b.Show()

	assert.Contains(t, drainToast(t, bus), "not a git repository")
}

func TestBranchShowWithoutBranchesToasts(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands(nil)
	b.Bus = bus

	b.Show()

	assert.Contains(t, drainToast(t, bus), "commit something first")
}

func TestBranchShowIgnoresMissingReflog(t *testing.T) {
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Recent = func(context.Context, string) ([]string, error) {
		return nil, errors.New("fatal: your current branch does not have any commits yet")
	}
	comp := &stubBuiltinComposer{}
	b.composer = comp

	b.Show()

	assert.NotNil(t, comp.branchAccept, "row order must not gate switching")
	assert.Empty(t, comp.branchRecent)
}

func TestSwitchToReportsFailureAndSuccess(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands(nil)
	b.Bus = bus

	var switched []string
	b.Switch = func(_ context.Context, _, ref string) error {
		switched = append(switched, ref)
		return errors.New("git switch target: your local changes would be overwritten — commit or stash first")
	}

	b.SwitchTo("target")
	waitFor(t, bus, "your local changes")

	b.Switch = func(_ context.Context, _, ref string) error {
		switched = append(switched, ref)
		return nil
	}
	b.SwitchTo("target")
	waitFor(t, bus, "Switched to target")
	assert.Equal(t, []string{"target", "target"}, switched)
}

func TestSwitchToRefusesToClaimAMoveWhenAlreadyThere(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands(nil)
	b.Bus = bus
	b.CurrentBranch = func(context.Context, string) string { return "main" }
	called := false
	b.Switch = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.SwitchTo("main")
	waitFor(t, bus, "Already on main")

	assert.False(t, called, "git would answer 'Switched to branch' for a no-op")
}

func TestSwitchToRefusedWhileStreaming(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands(nil)
	b.Bus = bus
	b.ui = &stubHost{stream: true}
	called := false
	b.Switch = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.SwitchTo("target")

	assert.False(t, called, "a running reply must not be repointed at another branch")
	assert.Contains(t, drainToast(t, bus), "Cannot switch branches")
}

func TestDeleteRemovesTheChosenBranchAndRefreshesRows(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}, {Name: "fix/x"}})
	b.Bus = bus
	var removed []string
	b.Remove = func(_ context.Context, _, name string) error {
		removed = append(removed, name)
		return nil
	}
	b.Branches = func(context.Context, string) ([]gitx.Branch, error) {
		if len(removed) == 0 {
			return []gitx.Branch{{Name: "main", Current: true}, {Name: "fix/x"}}, nil
		}
		return []gitx.Branch{{Name: "main", Current: true}}, nil
	}
	comp := &stubBuiltinComposer{}
	b.composer = comp

	b.Delete("fix/x")

	assert.Equal(t, []string{"fix/x"}, removed)
	names := make([]string, 0, len(comp.refreshedBranches))
	for _, item := range comp.refreshedBranches {
		names = append(names, item.Name)
	}
	assert.Equal(t, []string{"main"}, names, "the row is gone without reopening the picker")
	assert.Contains(t, drainToast(t, bus), "Deleted fix/x")
}

func TestDeleteRefusesTheCheckedOutBranch(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "main", Current: true}})
	b.Bus = bus
	called := false
	b.Remove = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.Delete("main")

	assert.False(t, called, "git would refuse with a path-laden error")
	assert.Contains(t, drainToast(t, bus), "switch to another branch first")
}

func TestDeleteRefusesRemoteTrackingBranches(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "feat"}, {Name: "origin/feat", Remote: true}})
	b.Bus = bus
	called := false
	b.Remove = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.Delete("origin/feat")

	assert.False(t, called, "the local feat is a different branch")
	assert.Contains(t, drainToast(t, bus), "Cannot delete remote-tracking origin/feat")
}

func TestDeleteReportsGitRefusal(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "fix/x"}})
	b.Bus = bus
	b.Remove = func(context.Context, string, string) error {
		return errors.New("git branch -d fix/x: the branch 'fix/x' is not fully merged — merge or rebase it first")
	}

	b.Delete("fix/x")

	assert.Contains(t, drainToast(t, bus), "not fully merged")
}

func TestDeleteRefusedWhileStreaming(t *testing.T) {
	bus := controller.NewBus(nil)
	b := stubBranchCommands([]gitx.Branch{{Name: "fix/x"}})
	b.Bus = bus
	b.ui = &stubHost{stream: true}
	called := false
	b.Remove = func(context.Context, string, string) error {
		called = true
		return nil
	}

	b.Delete("fix/x")

	assert.False(t, called)
	assert.Contains(t, drainToast(t, bus), "Cannot delete a branch")
}

func stubBranchCommands(branches []gitx.Branch) *BranchCommands {
	b := NewBranchCommands(context.Background(), nil, ".", nil, nil)
	b.CurrentBranch = func(context.Context, string) string { return "" }
	b.Branches = func(context.Context, string) ([]gitx.Branch, error) { return branches, nil }
	b.Recent = func(context.Context, string) ([]string, error) { return []string{"fix/x"}, nil }
	b.Preflight = func(context.Context, string) (gitx.Status, error) { return gitx.Status{}, nil }
	b.Switch = func(context.Context, string, string) error { return nil }
	b.Create = func(context.Context, string, string) error { return nil }
	b.CreateAt = func(context.Context, string, string, string) error { return nil }
	b.Remove = func(context.Context, string, string) error { return nil }
	return b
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
