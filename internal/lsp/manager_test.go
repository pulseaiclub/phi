package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The production constructor resolves against the real registry: claims are
// environment-independent, binary presence is not.
func TestNewManagerDefaultRegistry(t *testing.T) {
	t.Parallel()
	m := NewManager(t.TempDir())
	defer m.Close()

	assert.Equal(t, StateNoServer, m.Status("x.unknownext").State, "nothing claims unknown extensions")
	if m.defFor("x.py") == nil {
		// Only asserted when pyright is absent: machines that have it
		// installed resolve to a startable server instead.
		assert.Equal(t, StateMissing, m.Status("x.py").State, "registered but not installed is missing")
	}
}

// fakeServerDef spawns this test binary in canned language-server mode.
func fakeServerDef() ServerDef {
	return ServerDef{
		Name:        "fake",
		Cmd:         []string{os.Args[0]},
		Exts:        []string{".go"},
		DefaultLang: "go",
	}
}

func TestManagerNoServerForType(t *testing.T) {
	t.Parallel()
	m := newManager(t.TempDir(), nil)

	_, err := m.Definition(t.Context(), t.TempDir()+"/main.go", Position{Line: 1, Column: 1})
	require.ErrorIs(t, err, ErrNoServer, "an empty registry resolves nothing")

	assert.Equal(t, StateNoServer, m.Status("main.go").State)
	assert.Empty(t, m.Diagnostics("main.go"), "no server means no diagnostics")
	m.CloseDocument("main.go") // must not panic without a server
}

func TestManagerMissingBinary(t *testing.T) {
	t.Parallel()
	m := newManager(t.TempDir(), []ServerDef{{
		Name: "nowhere", Cmd: []string{"phi-lsp-not-installed-anywhere"},
		Exts: []string{".py"}, DefaultLang: "python",
	}})

	st := m.Status("app.py")
	require.Equal(t, StateMissing, st.State, "a registry entry without a binary is missing")
	assert.Empty(t, st.Server, "an unresolved definition has no name to show")

	_, err := m.Definition(t.Context(), "app.py", Position{Line: 1, Column: 1})
	require.Error(t, err, "queries against a missing binary fail instead of hanging")
}

// The end-to-end path: Manager spawns the fake subprocess, handshakes, and
// answers every query kind against it. Serial: t.Setenv cannot run in
// parallel tests, and these spawn real subprocesses anyway.
func TestManagerEndToEnd(t *testing.T) {
	root := t.TempDir()
	t.Setenv(phiFakeServerEnv, "1")
	m := newManager(root, []ServerDef{fakeServerDef()})
	defer m.Close()

	path := filepath.Join(root, "main.go")
	require.NoError(
		t,
		os.WriteFile(path, []byte("package main\n\nfunc Foo() {}\n\nfunc main() {\n\tFoo()\n}\n"), 0o644),
	)

	// Before any query the server is discovered but not yet spawned.
	assert.Equal(t, StateStarting, m.Status(path).State, "a discovered, unspawned server starts on the next query")

	pos := Position{Line: 3, Column: 6}
	locs, err := m.Definition(t.Context(), path, pos)
	require.NoError(t, err)
	require.Len(t, locs, 1)
	assert.Equal(t, path, locs[0].Path, "the fake echoes the queried document")

	refs, err := m.References(t.Context(), path, pos)
	require.NoError(t, err)
	assert.Len(t, refs, 2)

	hover, err := m.Hover(t.Context(), path, pos)
	require.NoError(t, err)
	require.NotNil(t, hover)
	assert.Contains(t, hover.Value, "**Foo**")

	syms, err := m.DocumentSymbols(t.Context(), path)
	require.NoError(t, err)
	require.Len(t, syms, 2)
	assert.Equal(t, "Foo", syms[0].Name)
	assert.Equal(t, 1, syms[1].Depth, "the child symbol nests under its parent")

	// The fake publishes a diagnostic on didOpen, which SyncDocument triggers.
	require.NoError(t, m.SyncDocument(t.Context(), path))
	require.Eventually(t, func() bool {
		return len(m.Diagnostics(path)) == 1
	}, 2*time.Second, 10*time.Millisecond, "diagnostics published on open land in the store")
	diag := m.Diagnostics(path)[0]
	assert.Equal(t, "fake oops", diag.Message)
	assert.Equal(t, 2, diag.Range.Start.Line, "published lines are 1-based")

	st := m.Status(path)
	assert.Equal(t, StateReady, st.State)
	assert.Equal(t, "fake", st.Server)

	m.CloseDocument(path)
	m.Close()
	_, err = m.Definition(t.Context(), path, pos)
	require.Error(t, err, "a closed manager refuses queries")
	assert.Contains(t, err.Error(), "closed")

	// Closing twice is fine.
	m.Close()
}

// Concurrent first queries share one spawn: one process, not five.
func TestManagerSingleFlightSpawn(t *testing.T) {
	root := t.TempDir()
	t.Setenv(phiFakeServerEnv, "1")
	marker := filepath.Join(root, "marker")
	t.Setenv(phiFakeServerMarker, marker)
	m := newManager(root, []ServerDef{fakeServerDef()})
	defer m.Close()

	path := filepath.Join(root, "main.go")
	require.NoError(t, os.WriteFile(path, []byte("package main\n"), 0o644))

	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = m.Definition(t.Context(), path, Position{Line: 1, Column: 1})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err, "worker %d", i)
	}

	markerData, err := os.ReadFile(marker)
	require.NoError(t, err, "the fake server ran at least once")
	assert.Len(t, strings.Split(strings.TrimRight(string(markerData), "\n"), "\n"), 1,
		"concurrent first queries must spawn exactly one server process")
}

// A server that keeps dying is respawned a bounded number of times, then
// reported as failed instead of looping forever.
func TestManagerRestartBound(t *testing.T) {
	root := t.TempDir()
	t.Setenv(phiFakeServerEnv, "1")
	t.Setenv(phiFakeServerCrash, "1")
	marker := filepath.Join(root, "marker")
	t.Setenv(phiFakeServerMarker, marker)
	m := newManager(root, []ServerDef{fakeServerDef()})
	defer m.Close()

	path := filepath.Join(root, "main.go")
	require.NoError(t, os.WriteFile(path, []byte("package main\n"), 0o644))

	// waitDead blocks until the current client is marked dead, so the next
	// query deterministically takes the respawn path instead of racing the
	// server's death notice.
	waitDead := func() {
		require.Eventually(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			c := m.clients[fakeServerDef().Name]
			return c != nil && c.alive() != nil
		}, 2*time.Second, 5*time.Millisecond)
	}

	// The first maxRestarts+1 queries each get a fresh doomed spawn: the
	// first needs no restart, the rest replace the dead client one by one.
	for range maxRestarts + 1 {
		_, err := m.Definition(t.Context(), path, Position{Line: 1, Column: 1})
		require.Error(t, err, "the fake dies after every handshake, so every query fails")
		waitDead()
	}

	// The next query hits the bound: an error, and no new process.
	_, err := m.Definition(t.Context(), path, Position{Line: 1, Column: 1})
	require.Error(t, err, "past the restart bound queries fail without respawning")

	markerData, readErr := os.ReadFile(marker)
	require.NoError(t, readErr)
	assert.Len(t, strings.Split(strings.TrimRight(string(markerData), "\n"), "\n"),
		maxRestarts+1, "spawns stop at the restart bound")

	st := m.Status(path)
	assert.Equal(t, StateFailed, st.State, "a dead server reports failed")
	assert.NotEmpty(t, st.Detail)
}

// Consecutive handshake failures are bounded too, so a broken binary does not
// get a fresh spawn attempt on every single query. The die-mode fake spawns
// fine but never answers the handshake.
func TestManagerStartFailureBound(t *testing.T) {
	root := t.TempDir()
	t.Setenv(phiFakeServerEnv, "1")
	t.Setenv(phiFakeServerDie, "1")
	m := newManager(root, []ServerDef{fakeServerDef()})
	defer m.Close()
	path := filepath.Join(root, "main.go")

	var lastErr error
	for range maxStartFailures + 1 {
		_, lastErr = m.Definition(t.Context(), path, Position{Line: 1, Column: 1})
		require.Error(t, lastErr)
	}
	assert.Contains(t, lastErr.Error(), "attempts",
		"past the bound the error names the attempt count, got: %v", lastErr)
	assert.Equal(t, StateFailed, m.Status(path).State)
}

// SyncDocument on a foreign file type reports ErrNoServer instead of spawning
// anything.
func TestManagerSyncDocumentNoServer(t *testing.T) {
	t.Parallel()
	m := newManager(t.TempDir(), []ServerDef{fakeServerDef()})
	defer m.Close()

	err := m.SyncDocument(t.Context(), t.TempDir()+"/notes.txt")
	require.ErrorIs(t, err, ErrNoServer)
}
