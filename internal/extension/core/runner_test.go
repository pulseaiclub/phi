package core

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/ui"
)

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
