package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAgentRootsOrder pins the root order: project .phi/agents from cwd up to
// the enclosing git root, then the user's ~/.phi/agents. Earlier roots win
// when two hold a spec with the same role name.
func TestAgentRootsOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	repo := filepath.Join(t.TempDir(), "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	nested := filepath.Join(repo, "pkg", "deep")
	require.NoError(t, os.MkdirAll(nested, 0o755))

	global := GlobalLayout{root: filepath.Join(home, ".phi")}
	got := resolveAgentPaths(global, nested)
	assert.Equal(t, []string{
		filepath.Join(nested, ".phi", "agents"),
		filepath.Join(repo, "pkg", ".phi", "agents"),
		filepath.Join(repo, ".phi", "agents"),
		global.AgentsDir(),
	}, got)
}

func TestAgentRootsOutsideRepo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cwd := filepath.Join(t.TempDir(), "plain")
	require.NoError(t, os.MkdirAll(cwd, 0o755))
	global := GlobalLayout{root: filepath.Join(home, ".phi")}

	// Outside a repository the walk runs to the filesystem root; every root is
	// <ancestor>/.phi/agents and the user dir still comes last.
	got := resolveAgentPaths(global, cwd)
	assert.Equal(t, filepath.Join(cwd, ".phi", "agents"), got[0])
	assert.Equal(t, global.AgentsDir(), got[len(got)-1])
}

func TestAgentRootsNoDuplicates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	global := GlobalLayout{root: filepath.Join(home, ".phi")}
	got := resolveAgentPaths(global, home)
	// cwd == home, outside a repo: the user dir repeats the cwd root, which
	// dedup must collapse — the path appears exactly once.
	count := 0
	for _, dir := range got {
		if dir == global.AgentsDir() {
			count++
		}
	}
	assert.Equal(t, 1, count, "the user dir must not duplicate the cwd root")
}

func TestAgentsDirUnderRoot(t *testing.T) {
	global := GlobalLayout{root: filepath.Join("home", ".phi")}
	assert.Equal(t, filepath.Join("home", ".phi", "agents"), global.AgentsDir())
}
