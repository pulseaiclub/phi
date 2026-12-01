package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// The runner drives an extension purely through Transport: with a fake
// carrier registered, no PXB subprocess exists anywhere in the path.
func TestRunnerDispatchesThroughTransport(t *testing.T) {
	var prompted []string
	fake := newFakeTransport()
	fake.tools = []pxb.RegisterTool{{Name: "ping"}}
	fake.cmds = []pxb.RegisterCommand{{Name: "go"}}
	fake.models = []pxb.RegisterModel{{Name: "m", Conn: pxb.ConnExt}}
	factory := TransportFactoryFn(func(context.Context, loader.Discovered, StartEnv) (Transport, error) {
		return fake, nil
	})

	r := NewRunnerWithHost(t.TempDir(), HostConfig{
		OnPrompt:   func(_ *Runner, _, text string) { prompted = append(prompted, text) },
		Transports: TransportSet{"fake": factory},
	})

	require.NoError(t, r.LoadExtension(t.Context(), loader.Discovered{
		Manifest: loader.Manifest{Name: "fake", Transport: "fake"},
	}))
	assert.Equal(t, FiberActive, r.ListExtensions()["fake"])
	assert.NotNil(t, fake.sink, "LoadExtension wires the host sink onto the transport")
	require.Len(t, r.ExtensionTools(), 1)
	assert.Equal(t, "ping", r.ExtensionTools()[0].Definition.Name)

	// Models registered through the transport are routable and stream through it.
	route, ok := r.LookupModel("m")
	require.True(t, ok)
	stream, err := r.ModelStream(t.Context(), route, pxb.ModelInvoke{})
	require.NoError(t, err)
	for _, err := range stream {
		require.NoError(t, err)
	}

	r.SetMeta("session-2", "/work")
	assert.Equal(t, [][2]string{{"session-2", "/work"}}, fake.metas)

	outcome, err := r.RunCommand("go", "now")
	require.NoError(t, err)
	assert.Equal(t, "submit:now", outcome.Submit)
	assert.Equal(t, []string{"go now"}, fake.invoked)

	// Spontaneous frames from the transport reach the host, and the reply
	// goes back through the same transport.
	fake.sink.HostRequest(7, true, pxb.HostRequest{Method: "send_user_message", Arg: "hi"})
	assert.Equal(t, []string{"hi"}, prompted)
	assert.Equal(t, []pxb.HostResult{{OK: true}}, fake.replies)

	require.NoError(t, r.UnloadExtension("fake"))
	assert.True(t, fake.Closed())
	assert.Empty(t, r.Names())
}

func TestToolFromDefReadable(t *testing.T) {
	got := toolFromDef(ext.Tool{Name: "read", Readable: true})
	assert.True(t, got.Definition.Readable)
	assert.Equal(t, "read", got.Definition.Name)
	assert.False(t, toolFromDef(ext.Tool{Name: "write"}).Definition.Readable)
}
