package core

import (
	"context"
	"errors"
	"fmt"
	"sync"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// FiberState represents the lifecycle state of an extension fiber.
type FiberState uint8

const (
	// FiberPending means the fiber has no transport: never started.
	FiberPending FiberState = iota
	// FiberLoading means the fiber is currently starting up.
	FiberLoading
	// FiberActive means the fiber is running and healthy.
	FiberActive
	// FiberFailed means the fiber encountered an error but retains its config.
	FiberFailed
	// FiberDisposed means the fiber has been permanently shut down.
	FiberDisposed
)

func (s FiberState) String() string {
	switch s {
	case FiberPending:
		return "pending"
	case FiberLoading:
		return "loading"
	case FiberActive:
		return "active"
	case FiberFailed:
		return "failed"
	case FiberDisposed:
		return "disposed"
	default:
		return "unknown"
	}
}

// Fiber owns one extension transport and its lifecycle.
//
// Two locks, on purpose:
//
//   - opMu serializes lifecycle operations. Starting and stopping block on
//     the transport (handshake, shutdown budget), so a reload's check-then-act
//     sequence has to stay atomic across that window. Without it, an unload
//     racing a reload can publish a live transport onto a disposed fiber — a
//     connection no map entry points at any more, so nothing would ever close
//     it.
//   - mu guards the fields those operations publish (state, transport, api,
//     err) and is the only lock read paths take.
type Fiber struct {
	// Immutable after construction.
	ID         string
	Discovered loader.Discovered

	opMu sync.Mutex

	mu        sync.RWMutex
	transport Transport
	api       *ext.API
	state     FiberState
	err       error // last start/reload/close failure
}

// StartEnv is everything a fiber needs to start its transport: where to write
// the child's log, the session context the extension is told about, and the
// factory set that picks the carrier from the manifest.
type StartEnv struct {
	LogDir    string
	Cwd       string
	SessionID string
	// Transports selects the carrier by Manifest.Transport; nil serves PXB only.
	Transports TransportSet
}

// NewFiber creates a fiber from a discovered extension. No transport is started.
func NewFiber(id string, discovered loader.Discovered) *Fiber {
	return &Fiber{ID: id, Discovered: discovered, state: FiberPending}
}

// Attach installs an API and state without a transport. Host-side benchmarks
// use it to build hand-made fibers whose read paths match a handshaken one;
// production code must go through Load / Reload instead.
func (f *Fiber) Attach(api *ext.API, state FiberState) {
	f.mu.Lock()
	f.api = api
	f.state = state
	f.mu.Unlock()
}

// State reports the lifecycle state. An Active fiber whose transport closed
// on its own reports Failed: the host must not advertise an extension it can
// no longer call.
func (f *Fiber) State() FiberState {
	f.mu.RLock()
	state, tr := f.state, f.transport
	f.mu.RUnlock()
	if state == FiberActive && (tr == nil || tr.Closed()) {
		return FiberFailed
	}
	return state
}

// Error returns the last lifecycle error, or nil.
func (f *Fiber) Error() error {
	f.mu.RLock()
	err, state, tr := f.err, f.state, f.transport
	f.mu.RUnlock()
	if err == nil && state == FiberActive && (tr == nil || tr.Closed()) {
		return errors.New("extension transport closed")
	}
	return err
}

// Transport returns the live connection, or nil when the fiber has none.
func (f *Fiber) Transport() Transport {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.transport
}

// API returns the extension API, or nil when the fiber has no transport.
func (f *Fiber) API() *ext.API {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.api
}

// Load starts the extension transport and transitions to Active.
func (f *Fiber) Load(ctx context.Context, env StartEnv) error {
	f.opMu.Lock()
	defer f.opMu.Unlock()

	f.mu.Lock()
	switch f.state {
	case FiberActive:
		f.mu.Unlock()
		return fmt.Errorf("fiber %q already active", f.ID)
	case FiberDisposed:
		f.mu.Unlock()
		return fmt.Errorf("fiber %q is disposed", f.ID)
	}
	f.state = FiberLoading
	f.err = nil
	f.mu.Unlock()

	tr, api, err := f.startTransport(ctx, env)
	if err != nil {
		f.mu.Lock()
		f.state = FiberFailed
		f.err = err
		f.mu.Unlock()
		return err
	}

	f.mu.Lock()
	f.transport = tr
	f.api = api
	f.state = FiberActive
	f.mu.Unlock()

	debuglog.Logf("fiber %q: active", f.ID)
	return nil
}

// Reload hot-swaps the transport: the replacement is started and handshaken
// before the old one is closed, so a broken build leaves the running
// extension in place. A replacement that fails to start leaves the old
// transport Active and records the error — the extension is still serving
// tools, and reporting it as failed would be a lie the UI cannot recover from.
func (f *Fiber) Reload(ctx context.Context, env StartEnv) error {
	f.opMu.Lock()
	defer f.opMu.Unlock()

	f.mu.RLock()
	state, old := f.state, f.transport
	f.mu.RUnlock()

	if state == FiberDisposed {
		return fmt.Errorf("fiber %q is disposed", f.ID)
	}

	tr, api, err := f.startTransport(ctx, env)
	if err != nil {
		f.mu.Lock()
		f.err = err
		if old == nil || old.Closed() {
			f.state = FiberFailed
		}
		f.mu.Unlock()
		return err
	}

	f.mu.Lock()
	f.transport = tr
	f.api = api
	f.state = FiberActive
	f.err = nil
	f.mu.Unlock()

	if old != nil {
		// Detached on purpose: the replacement already serves, and closing the
		// old transport waits out its shutdown budget. Blocking here would make
		// every reload as slow as the slowest child shutdown.
		go func() {
			if err := old.Close(); err != nil {
				debuglog.Logf("fiber %q: closing replaced transport: %v", f.ID, err)
			}
		}()
	}

	debuglog.Logf("fiber %q: reloaded", f.ID)
	return nil
}

// Unload stops the extension transport and transitions to Disposed. The
// transport is detached before the close: once Unload returns from the map no
// reader can reach this fiber through the runner, so the graceful-close
// window is below the state abstraction's resolution.
func (f *Fiber) Unload() error {
	f.opMu.Lock()
	defer f.opMu.Unlock()

	f.mu.Lock()
	if f.state == FiberDisposed {
		f.mu.Unlock()
		return nil
	}
	tr := f.transport
	f.state = FiberDisposed
	f.transport = nil
	f.api = nil
	f.mu.Unlock()

	var err error
	if tr != nil {
		err = tr.Close()
		if err != nil {
			f.mu.Lock()
			f.err = err
			f.mu.Unlock()
		}
	}

	debuglog.Logf("fiber %q: disposed", f.ID)
	return err
}

// startTransport asks the factory set for the manifest's carrier and builds
// the API from its registrations. Start failures surface here, so callers
// never publish a half-ready transport.
func (f *Fiber) startTransport(ctx context.Context, env StartEnv) (Transport, *ext.API, error) {
	tr, err := env.Transports.Start(ctx, f.Discovered, env)
	if err != nil {
		return nil, nil, fmt.Errorf("start: %w", err)
	}
	api := ext.NewAPI()
	BuildAPI(api, f.ID, tr)
	return tr, api, nil
}
