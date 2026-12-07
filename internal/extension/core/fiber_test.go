package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/transport"
)

func TestFiberLoadFailureAndDispose(t *testing.T) {
	discovered := loader.Extension{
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
	f := NewFiber("idle", loader.Extension{Manifest: loader.Manifest{Name: "idle"}})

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
	factory := transport.FactoryFn(
		func(_ context.Context, _ loader.Extension, env StartEnv) (transport.Transport, error) {
			fake := newFakeTransport()
			started = append(started, fake)
			envs = append(envs, env)
			return fake, nil
		},
	)
	f := NewFiber("fake", loader.Extension{Manifest: loader.Manifest{Name: "fake", Transport: "fake"}})
	env := StartEnv{LogDir: t.TempDir(), Transports: transport.Set{"fake": factory}}

	require.NoError(t, f.Load(t.Context(), env))
	assert.Equal(t, FiberActive, f.State())
	assert.Same(t, started[0], f.Transport(), "the factory's transport is what the fiber publishes")
	assert.NotNil(t, f.API())
	assert.Equal(t, env.LogDir, envs[0].LogDir, "the factory sees the start env")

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

func TestFiberReportsClosedTransport(t *testing.T) {
	tr := newFakeTransport()
	factory := transport.FactoryFn(func(context.Context, loader.Extension, StartEnv) (transport.Transport, error) {
		return tr, nil
	})
	f := NewFiber("fake", loader.Extension{Manifest: loader.Manifest{Name: "fake", Transport: "fake"}})
	require.NoError(t, f.Load(t.Context(), StartEnv{Transports: transport.Set{"fake": factory}}))
	require.NoError(t, tr.Close())
	assert.Equal(t, FiberFailed, f.State())
	assert.Error(t, f.Error())
}

func TestFiberReloadRejectsNilTransport(t *testing.T) {
	old := newFakeTransport()
	old.tools = []pxb.RegisterTool{{Name: "ping"}}
	var next transport.Transport = old
	factory := transport.FactoryFn(func(context.Context, loader.Extension, StartEnv) (transport.Transport, error) {
		return next, nil
	})
	f := NewFiber("fake", loader.Extension{Manifest: loader.Manifest{Name: "fake", Transport: "fake"}})
	env := StartEnv{Transports: transport.Set{"fake": factory}}
	require.NoError(t, f.Load(t.Context(), env))

	next = nil
	require.ErrorContains(t, f.Reload(t.Context(), env), "nil transport")
	assert.Equal(t, FiberActive, f.State())
	assert.Same(t, old, f.Transport())
	tools := f.API().Tools()
	require.Len(t, tools, 1)
	result, err := tools[0].Execute(t.Context(), nil)
	require.NoError(t, err)
	assert.Equal(t, "fake:ping", result.Content)
}

func TestFiberLoadRejectsBadTransport(t *testing.T) {
	d := loader.Extension{Manifest: loader.Manifest{Name: "x", Transport: "carrier"}}

	t.Run("unknown name", func(t *testing.T) {
		f := NewFiber("x", d)
		err := f.Load(t.Context(), StartEnv{Transports: transport.Set{}})
		require.ErrorContains(t, err, `unknown transport "carrier"`)
		assert.Equal(t, FiberFailed, f.State())
		assert.Nil(t, f.Transport(), "a failed start publishes nothing")
	})

	t.Run("factory error", func(t *testing.T) {
		boom := errors.New("dial: refused")
		f := NewFiber("x", d)
		failing := transport.FactoryFn(func(context.Context, loader.Extension, StartEnv) (transport.Transport, error) {
			return nil, boom
		})
		err := f.Load(t.Context(), StartEnv{Transports: transport.Set{"carrier": failing}})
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
