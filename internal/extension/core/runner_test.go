package core

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/ui"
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

func TestHandleHostRequestSelectInputProgress(t *testing.T) {
	progress := make(chan ext.ProgressRequest, 1)
	var selected ext.SelectRequest
	var input ext.InputRequest
	surface := ui.Funcs{
		SelectFn: func(req ext.SelectRequest) ext.SelectReply {
			selected = req
			return ext.SelectReply{Index: 1, Value: "large", OK: true}
		},
		InputFn: func(req ext.InputRequest) ext.InputReply {
			input = req
			return ext.InputReply{Value: "secret", OK: true}
		},
		ProgressFn: func(req ext.ProgressRequest) { progress <- req },
	}
	runner := &Runner{}
	selectReq := ext.SelectRequest{Title: "Model", Options: []string{"small", "large"}, Default: 1}
	inputReq := ext.InputRequest{Title: "Token", Placeholder: "secret", Password: true}

	for _, tc := range []struct {
		id     uint32
		method string
		arg    any
		check  func()
	}{
		{7, "select", selectReq, func() { assert.Equal(t, selectReq, selected) }},
		{8, "input", inputReq, func() { assert.Equal(t, inputReq, input) }},
	} {
		arg, err := json.Marshal(tc.arg)
		require.NoError(t, err)
		read, write := io.Pipe()
		proc := &Proc{stdin: write, wr: pxb.NewWriter(write)}
		go runner.handleHostRequest(
			proc,
			tc.id,
			true,
			pxb.HostRequest{Method: tc.method, Arg: string(arg)},
			surface,
			nil,
		)
		frame, err := pxb.NewReader(read).Read()
		require.NoError(t, err)
		require.Equal(t, pxb.TypeHostResult, frame.Type)
		require.Equal(t, tc.id, frame.ID)
		result, err := pxb.DecodeHostResult(pxb.CloneBody(frame))
		require.NoError(t, err)
		assert.True(t, result.OK)
		var got any
		require.NoError(t, json.Unmarshal([]byte(result.Body), &got))
		assert.NotNil(t, got)
		tc.check()
		_ = read.Close()
		_ = write.Close()
	}

	progressReq := ext.ProgressRequest{Key: "build", Label: "Building", Current: 3, Total: 5}
	progressArg, err := json.Marshal(progressReq)
	require.NoError(t, err)
	runner.handleHostRequest(nil, 0, false, pxb.HostRequest{Method: "progress", Arg: string(progressArg)}, surface, nil)
	select {
	case got := <-progress:
		assert.Equal(t, progressReq, got)
	case <-time.After(time.Second):
		require.FailNow(t, "progress request was not dispatched")
	}
}

func TestNewRunnerWithHostProvidesNopUI(t *testing.T) {
	r := NewRunnerWithHost("", HostConfig{})
	require.NotNil(t, r.ui)
	require.NotNil(t, r.host.UI)
	ctx := r.context()
	require.NotNil(t, ctx.UI)
	assert.False(t, ctx.UI.Confirm("Proceed?", ""))
	assert.False(t, ctx.UI.Select(ext.SelectRequest{Options: []string{"a"}}).OK)
	assert.False(t, ctx.UI.Input(ext.InputRequest{}).OK)
	assert.NotPanics(t, func() { ctx.UI.Progress(ext.ProgressRequest{Key: "build"}) })
}
