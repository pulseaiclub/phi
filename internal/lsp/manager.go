package lsp

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Manager coordinates language servers for one workspace root: it discovers
// installed servers per file type, spawns them lazily on the first query
// touching that type, replaces crashed servers a bounded number of times, and
// shuts everything down when the session ends.
//
// All Manager methods are safe for concurrent use.
type Manager struct {
	root string

	// registry is the ordered server catalog the manager discovers against;
	// DefaultServers in production, a fake in tests.
	registry []ServerDef

	mu         sync.Mutex
	byExt      map[string]*ServerDef // ext -> resolved definition, from the first discover
	clients    map[string]*Client    // server name -> live client
	spawning   map[string]*spawn     // server name -> in-flight spawn, for single-flight
	restarts   map[string]int        // server name -> crash respawns so far
	failures   map[string]int        // server name -> consecutive failed handshakes
	discovered bool
	closed     bool
}

// spawn carries one in-flight server start so concurrent first queries share
// a single process instead of racing to spawn several.
type spawn struct {
	done chan struct{}
}

const (
	// maxRestarts bounds how often one crashed language server is respawned.
	maxRestarts = 3
	// maxStartFailures bounds consecutive failed handshakes before the
	// manager reports the server as failed instead of retrying on every
	// query.
	maxStartFailures = 3
)

// ErrNoServer is returned when no registry server handles a file's type.
var ErrNoServer = errors.New("no language server for this file type")

// NewManager builds a manager for the workspace at root. Servers are
// discovered on first use, so constructing one costs nothing.
func NewManager(root string) *Manager {
	return newManager(root, DefaultServers)
}

// newManager is the testable constructor: tests inject a registry with a fake
// server definition instead of depending on what is installed.
func newManager(root string, registry []ServerDef) *Manager {
	m := &Manager{
		root:     root,
		byExt:    map[string]*ServerDef{},
		clients:  map[string]*Client{},
		spawning: map[string]*spawn{},
		restarts: map[string]int{},
		failures: map[string]int{},
		registry: registry,
	}
	return m
}

// State is the lifecycle phase of the server responsible for a file type.
type State int

const (
	// StateNoServer: no registry server handles this file type.
	StateNoServer State = iota
	// StateMissing: a registry server claims the type but no binary is found.
	StateMissing
	// StateFailed: the server failed to start or crashed too often.
	StateFailed
	// StateStarting: the server process is spawning or handshaking.
	StateStarting
	// StateIndexing: the server is up and chewing through the workspace.
	StateIndexing
	// StateReady: the server is up and answering queries.
	StateReady
)

// Status reports the lifecycle phase of the server responsible for a file.
type Status struct {
	// Server is the resolved server name, empty when none is responsible.
	Server string
	// State is the lifecycle phase.
	State State
	// Detail carries the failure cause when State is StateFailed.
	Detail string
}

// client returns the live client for the server responsible for path,
// spawning it on first use. Concurrent callers for the same server share one
// spawn; a server that crashed is replaced up to maxRestarts times, and one
// whose handshake keeps failing is reported instead of retried forever.
func (m *Manager) client(ctx context.Context, path string) (*Client, error) {
	def := m.defFor(path)
	if def == nil {
		return nil, fmt.Errorf("%s: %w", path, ErrNoServer)
	}
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, errors.New("lsp manager is closed")
		}
		if c := m.clients[def.Name]; c != nil && c.alive() == nil {
			m.mu.Unlock()
			return c, nil
		}
		if inFlight := m.spawning[def.Name]; inFlight != nil {
			m.mu.Unlock()
			select {
			case <-inFlight.done: // loop back and pick up the result
				continue
			case <-ctx.Done():
				return nil, fmt.Errorf("start %s: %w", def.Name, ctx.Err())
			}
		}
		if c := m.clients[def.Name]; c != nil {
			// Dead client on the books: respawn a bounded number of times.
			err := c.alive()
			if m.restarts[def.Name] >= maxRestarts {
				m.mu.Unlock()
				return nil, fmt.Errorf("%s: %w", def.Name, err)
			}
			m.restarts[def.Name]++
			delete(m.clients, def.Name)
		} else if m.failures[def.Name] >= maxStartFailures {
			err := fmt.Errorf("%s: failed to start after %d attempts", def.Name, m.failures[def.Name])
			m.mu.Unlock()
			return nil, err
		}
		sp := &spawn{done: make(chan struct{})}
		m.spawning[def.Name] = sp
		m.mu.Unlock()

		c, spawnErr := m.startClient(ctx, def)

		m.mu.Lock()
		delete(m.spawning, def.Name)
		switch {
		case spawnErr != nil:
			m.failures[def.Name]++
		case m.closed:
			// The manager shut down while we were starting; discard.
		default:
			m.clients[def.Name] = c
			m.failures[def.Name] = 0
		}
		m.mu.Unlock()
		close(sp.done)

		if spawnErr != nil {
			return nil, spawnErr
		}
		if m.closed {
			c.Shutdown()
			return nil, errors.New("lsp manager is closed")
		}
	}
}

// startClient spawns and handshakes one server, bounding the handshake so a
// hung binary cannot hold the caller past its own deadline (or 30s).
func (m *Manager) startClient(ctx context.Context, def *ServerDef) (*Client, error) {
	handshake, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	return NewClient(handshake, *def, m.root)
}

// defFor resolves the server definition responsible for a file, discovering
// installed servers on first use. Nil when nothing handles the file type.
func (m *Manager) defFor(path string) *ServerDef {
	ext := extOf(path)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.discovered {
		m.discoverLocked()
	}
	return m.byExt[ext]
}

// discoverLocked resolves which registry servers are installed and claims
// their extensions. Registry order decides precedence: the first installed
// server claiming an extension wins it.
func (m *Manager) discoverLocked() {
	m.discovered = true
	for i := range m.registry {
		resolved, ok := m.registry[i].resolve()
		if !ok {
			continue
		}
		def := resolved
		for _, ext := range def.Exts {
			if m.byExt[ext] == nil {
				m.byExt[ext] = &def
			}
		}
	}
}

// Definition resolves the definition site(s) of the symbol at pos in path,
// spawning the responsible server on first use.
func (m *Manager) Definition(ctx context.Context, path string, pos Position) ([]Location, error) {
	c, err := m.client(ctx, path)
	if err != nil {
		return nil, err
	}
	return c.Definition(ctx, path, pos)
}

// References resolves the reference sites of the symbol at pos in path.
func (m *Manager) References(ctx context.Context, path string, pos Position) ([]Location, error) {
	c, err := m.client(ctx, path)
	if err != nil {
		return nil, err
	}
	return c.References(ctx, path, pos)
}

// Hover asks the responsible server what the symbol at pos is.
func (m *Manager) Hover(ctx context.Context, path string, pos Position) (*Hover, error) {
	c, err := m.client(ctx, path)
	if err != nil {
		return nil, err
	}
	return c.Hover(ctx, path, pos)
}

// DocumentSymbols returns the outline of path from the responsible server.
func (m *Manager) DocumentSymbols(ctx context.Context, path string) ([]Symbol, error) {
	c, err := m.client(ctx, path)
	if err != nil {
		return nil, err
	}
	return c.DocumentSymbols(ctx, path)
}

// Diagnostics returns the latest diagnostics published for path. Files with
// no running server return an empty slice: falling back to the build tool's
// output is the caller's business.
func (m *Manager) Diagnostics(path string) []Diagnostic {
	m.mu.Lock()
	if !m.discovered {
		m.discoverLocked()
	}
	def := m.byExt[extOf(path)]
	c := m.clients[defName(def)]
	m.mu.Unlock()
	if def == nil || c == nil || c.alive() != nil {
		return []Diagnostic{}
	}
	return c.Diagnostics(path)
}

// SyncDocument pushes the current on-disk contents of path to its server,
// spawning the server if needed. Call it after phi writes a file.
func (m *Manager) SyncDocument(ctx context.Context, path string) error {
	c, err := m.client(ctx, path)
	if err != nil {
		return err
	}
	return c.SyncDocument(path)
}

// CloseDocument closes path server-side when its server is running; it never
// spawns one just to close a document.
func (m *Manager) CloseDocument(path string) {
	m.mu.Lock()
	def := m.byExt[extOf(path)]
	c := m.clients[defName(def)]
	m.mu.Unlock()
	if def != nil && c != nil && c.alive() == nil {
		c.CloseDocument(path)
	}
}

// Status reports the lifecycle phase of the server responsible for a file.
func (m *Manager) Status(path string) Status {
	def := m.defFor(path)
	if def == nil {
		if len(m.registryFor(path)) > 0 {
			return Status{State: StateMissing}
		}
		return Status{State: StateNoServer}
	}
	st := Status{Server: def.Name, State: StateReady}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Status{Server: def.Name, State: StateMissing, Detail: "manager closed"}
	}
	if m.failures[def.Name] >= maxStartFailures {
		return Status{
			Server: def.Name,
			State:  StateFailed,
			Detail: fmt.Sprintf("failed to start after %d attempts", m.failures[def.Name]),
		}
	}
	if _, starting := m.spawning[def.Name]; starting {
		st.State = StateStarting
		return st
	}
	c := m.clients[def.Name]
	if c == nil {
		// Discovered and not yet spawned: the next query will start it.
		st.State = StateStarting
		return st
	}
	if err := c.alive(); err != nil {
		return Status{Server: def.Name, State: StateFailed, Detail: err.Error()}
	}
	if c.Busy() {
		st.State = StateIndexing
	}
	return st
}

// Close shuts every running server down. Safe to call more than once.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	clients := make([]*Client, 0, len(m.clients))
	for _, c := range m.clients {
		clients = append(clients, c)
	}
	m.clients = map[string]*Client{}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Go(c.Shutdown)
	}
	wg.Wait()
}

// registryFor lists this manager's registry definitions claiming a file's
// extension, in precedence order.
func (m *Manager) registryFor(path string) []ServerDef {
	ext := extOf(path)
	var out []ServerDef
	for _, def := range m.registry {
		if def.claims(ext) {
			out = append(out, def)
		}
	}
	return out
}

// defName dereferences a possibly nil definition for map lookups.
func defName(def *ServerDef) string {
	if def == nil {
		return ""
	}
	return def.Name
}
