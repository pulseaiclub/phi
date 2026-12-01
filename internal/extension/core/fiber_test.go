package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/extension/loader"
)

func TestFiberLoadFailureAndDispose(t *testing.T) {
	discovered := loader.Discovered{
		Manifest: loader.Manifest{Name: "broken", Exec: "/nonexistent/phi-test-ext"},
		Path:     t.TempDir(),
	}
	f := NewFiber("broken", discovered)
	require.Equal(t, FiberPending, f.State())

	err := f.Load(t.Context(), StartEnv{LogDir: t.TempDir()})
	require.Error(t, err)
	assert.Equal(t, FiberFailed, f.State())
	assert.Error(t, f.Error())

	require.NoError(t, f.Unload())
	assert.Equal(t, FiberDisposed, f.State())

	// Unloading twice is a no-op, and a disposed fiber cannot come back.
	require.NoError(t, f.Unload())
	assert.Equal(t, FiberDisposed, f.State())
	assert.Error(t, f.Load(t.Context(), StartEnv{LogDir: t.TempDir()}))
}

func TestFiberStateMachineGuards(t *testing.T) {
	f := NewFiber("idle", loader.Discovered{Manifest: loader.Manifest{Name: "idle"}})

	// A disposed fiber refuses reloads instead of starting a second process.
	require.NoError(t, f.Unload())
	assert.Equal(t, FiberDisposed, f.State())
	assert.ErrorContains(t, f.Reload(t.Context(), StartEnv{}), "disposed")
}

// The fiber never touches the concrete transport: the factory set picks it
// from the manifest, and every lifecycle operation goes through the interface.
func TestFiberLifecycleThroughTransportFactory(t *testing.T) {
	var started []*fakeTransport
	var envs []StartEnv
	factory := TransportFactoryFn(func(_ context.Context, _ loader.Discovered, env StartEnv) (Transport, error) {
		fake := newFakeTransport()
		started = append(started, fake)
		envs = append(envs, env)
		return fake, nil
	})
	f := NewFiber("fake", loader.Discovered{Manifest: loader.Manifest{Name: "fake", Transport: "fake"}})
	env := StartEnv{LogDir: t.TempDir(), Transports: TransportSet{"fake": factory}}

	require.NoError(t, f.Load(t.Context(), env))
	assert.Equal(t, FiberActive, f.State())
	assert.Same(t, started[0], f.Transport(), "the factory's transport is what the fiber publishes")
	assert.NotNil(t, f.API())
	assert.Equal(t, env.LogDir, envs[0].LogDir, "the factory sees the start env")

	// A transport that closed on its own flips an active fiber to failed.
	require.NoError(t, started[0].Close())
	assert.Equal(t, FiberFailed, f.State())
	assert.Error(t, f.Error())

	// Reload starts the replacement first, then closes the old transport.
	require.NoError(t, f.Reload(t.Context(), env))
	require.Len(t, started, 2)
	assert.Same(t, started[1], f.Transport())
	assert.Equal(t, FiberActive, f.State())
	assert.NoError(t, f.Error())
	assert.Eventually(t, started[0].Closed, time.Second, time.Millisecond, "the replaced transport is closed")

	require.NoError(t, f.Unload())
	assert.Nil(t, f.Transport())
	assert.Nil(t, f.API())
	assert.True(t, started[1].Closed())
	assert.Equal(t, FiberDisposed, f.State())
}

func TestFiberLoadRejectsBadTransport(t *testing.T) {
	d := loader.Discovered{Manifest: loader.Manifest{Name: "x", Transport: "carrier"}}

	t.Run("unknown name", func(t *testing.T) {
		f := NewFiber("x", d)
		err := f.Load(t.Context(), StartEnv{Transports: TransportSet{}})
		require.ErrorContains(t, err, `unknown transport "carrier"`)
		assert.Equal(t, FiberFailed, f.State())
		assert.Nil(t, f.Transport(), "a failed start publishes nothing")
	})

	t.Run("factory error", func(t *testing.T) {
		boom := errors.New("dial: refused")
		f := NewFiber("x", d)
		failing := TransportFactoryFn(func(context.Context, loader.Discovered, StartEnv) (Transport, error) {
			return nil, boom
		})
		err := f.Load(t.Context(), StartEnv{Transports: TransportSet{"carrier": failing}})
		require.ErrorIs(t, err, boom)
		assert.ErrorContains(t, err, "start:")
		assert.Equal(t, FiberFailed, f.State())
		assert.ErrorIs(t, f.Error(), boom)
	})
}

func TestFiberStateStrings(t *testing.T) {
	assert.Equal(t, "pending", FiberPending.String())
	assert.Equal(t, "loading", FiberLoading.String())
	assert.Equal(t, "active", FiberActive.String())
	assert.Equal(t, "failed", FiberFailed.String())
	assert.Equal(t, "disposed", FiberDisposed.String())
	assert.Equal(t, "unknown", FiberState(99).String())
}
