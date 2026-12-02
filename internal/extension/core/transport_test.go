package core

import (
	"context"
	"encoding/json"
	"iter"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// fakeTransport is a hand-built Transport with no PXB behind it: the kernel
// must work against the interface alone. Every call is recorded.
type fakeTransport struct {
	tools     []pxb.RegisterTool
	cmds      []pxb.RegisterCommand
	models    []pxb.RegisterModel
	events    map[uint16]struct{}
	intercept map[uint16]struct{}

	sink       HostSink
	calls      []string // CallTool names
	invoked    []string // CallCommand "name args"
	intercepts []pxb.InterceptReq
	emitted    []pxb.EventNotify
	metas      [][2]string
	replies    []pxb.HostResult
	closed     atomic.Bool
}

var _ Transport = (*fakeTransport)(nil)

func newFakeTransport() *fakeTransport {
	return &fakeTransport{events: map[uint16]struct{}{}, intercept: map[uint16]struct{}{}}
}

func (f *fakeTransport) Tools() []pxb.RegisterTool {
	return append([]pxb.RegisterTool(nil), f.tools...)
}

func (f *fakeTransport) Commands() []pxb.RegisterCommand {
	return append([]pxb.RegisterCommand(nil), f.cmds...)
}

func (f *fakeTransport) Models() []pxb.RegisterModel {
	return append([]pxb.RegisterModel(nil), f.models...)
}

func (f *fakeTransport) HasCommand(name string) bool {
	for _, c := range f.cmds {
		if c.Name == name {
			return true
		}
	}
	return false
}

func (f *fakeTransport) WantsEvent(code uint16) bool {
	_, ok := f.events[code]
	return ok
}

func (f *fakeTransport) WantsIntercept(code uint16) bool {
	_, ok := f.intercept[code]
	return ok
}

func (f *fakeTransport) CallTool(_ context.Context, name string, _ json.RawMessage) (ext.ToolResult, error) {
	f.calls = append(f.calls, name)
	return ext.ToolResult{Content: "fake:" + name}, nil
}

func (*fakeTransport) CallToolDetail(context.Context, string, json.RawMessage) (string, error) {
	return "detail", nil
}

func (f *fakeTransport) CallCommand(_ context.Context, name, args string) (pxb.CommandResponse, error) {
	f.invoked = append(f.invoked, name+" "+args)
	if args == "fail" {
		return pxb.CommandResponse{Error: "boom"}, nil
	}
	return pxb.CommandResponse{OK: true, Submit: "submit:" + args}, nil
}

func (f *fakeTransport) Intercept(_ context.Context, req pxb.InterceptReq) (pxb.InterceptResp, error) {
	f.intercepts = append(f.intercepts, req)
	return pxb.InterceptResp{}, nil
}

func (*fakeTransport) StreamModel(context.Context, pxb.ModelInvoke) iter.Seq2[pxb.ModelStreamEvent, error] {
	return func(yield func(pxb.ModelStreamEvent, error) bool) {
		yield(pxb.ModelStreamEvent{Type: "done"}, nil)
	}
}

func (f *fakeTransport) Emit(ev pxb.EventNotify) { f.emitted = append(f.emitted, ev) }

func (f *fakeTransport) PushSessionMeta(sessionID, cwd string) {
	f.metas = append(f.metas, [2]string{sessionID, cwd})
}

func (f *fakeTransport) ReplyHost(_ uint32, res pxb.HostResult) { f.replies = append(f.replies, res) }

func (f *fakeTransport) SetHostSink(sink HostSink) { f.sink = sink }

func (f *fakeTransport) Close() error {
	f.closed.Store(true)
	return nil
}

func (f *fakeTransport) Closed() bool { return f.closed.Load() }

func TestTransportSetSelectsByManifest(t *testing.T) {
	d := loader.Discovered{Manifest: loader.Manifest{Name: "x"}}

	// No transport named and no set: the PXB subprocess, which here fails on
	// the missing exec — proof the default still funnels into StartProc.
	tr, err := TransportSet(nil).Start(t.Context(), d, StartEnv{})
	require.ErrorContains(t, err, "empty exec")
	assert.Equal(t, Transport(nil), tr, "a failed start must return a nil interface")

	d.Manifest.Transport = TransportPXB
	tr, err = TransportSet(nil).Start(t.Context(), d, StartEnv{})
	require.ErrorContains(t, err, "empty exec")
	assert.Equal(t, Transport(nil), tr, "a failed start must return a nil interface")

	fake := newFakeTransport()
	factory := TransportFactoryFn(
		func(_ context.Context, got loader.Discovered, env StartEnv) (Transport, error) {
			assert.Equal(t, "x", got.Manifest.Name)
			assert.Equal(t, "/logs", env.LogDir)
			assert.Equal(t, "/work", env.Cwd)
			assert.Equal(t, "session", env.SessionID)
			return fake, nil
		},
	)
	env := StartEnv{LogDir: "/logs", Cwd: "/work", SessionID: "session"}
	set := TransportSet{"carrier": factory}
	d.Manifest.Transport = "carrier"
	got, err := set.Start(t.Context(), d, env)
	require.NoError(t, err)
	assert.Same(t, fake, got)

	// A registered factory may also take over the PXB name.
	set[TransportPXB] = factory
	d.Manifest.Transport = ""
	got, err = set.Start(t.Context(), d, env)
	require.NoError(t, err)
	assert.Same(t, fake, got)

	// An unknown name is an error, not a silent fallback.
	d.Manifest.Transport = "typo"
	_, err = set.Start(t.Context(), d, StartEnv{})
	require.ErrorContains(t, err, `extension "x": unknown transport "typo"`)
}

// BuildAPI is the carrier-agnostic half of the old Proc.BuildAPI: every shim
// must forward through the Transport it was given.
func TestBuildAPIWiresTransport(t *testing.T) {
	fake := newFakeTransport()
	fake.tools = []pxb.RegisterTool{{
		Name:        "ping",
		Description: "Ping",
		SchemaJSON:  []byte(`{"type":"object","properties":{"a":{"type":"string"}}}`),
		HasDetail:   true,
		Readable:    true,
	}}
	fake.cmds = []pxb.RegisterCommand{{Name: "go", Description: "Go", NeedsArgs: true}}
	fake.events[pxb.EvAgentStart] = struct{}{}
	fake.intercept[pxb.EvUserInput] = struct{}{}

	api := ext.NewAPI()
	BuildAPI(api, "fake", fake)

	tools := api.Tools()
	require.Len(t, tools, 1)
	assert.Equal(t, "ping", tools[0].Name)
	assert.True(t, tools[0].Readable)
	props, ok := tools[0].Parameters["properties"].(map[string]any)
	require.True(t, ok, "schema must be decoded into parameters")
	assert.Equal(t, map[string]any{"type": "string"}, props["a"])
	res, err := tools[0].Execute(t.Context(), json.RawMessage(`{"a":"b"}`))
	require.NoError(t, err)
	assert.Equal(t, "fake:ping", res.Content)
	assert.Equal(t, "detail", tools[0].DetailFromArgs(json.RawMessage(`{}`)))
	assert.Equal(t, []string{"ping"}, fake.calls)

	entries := api.CommandEntries()
	require.Len(t, entries, 1)
	assert.True(t, entries[0].NeedsArgs)
	cmd := api.Commands()["go"]
	require.NoError(t, cmd.Handler("now", api.NewContext()))
	assert.ErrorContains(t, cmd.Handler("fail", api.NewContext()), "boom")
	assert.Equal(t, []string{"go now", "go fail"}, fake.invoked)

	// Only subscribed events get shims, on both the emit and the intercept side.
	assert.Len(t, api.Handlers(ext.EventAgentStart), 1)
	assert.Empty(t, api.Handlers(ext.EventSessionStart))
	assert.Len(t, api.Handlers(ext.EventUserInput), 1)
	assert.Empty(t, api.Handlers(ext.EventToolCall))

	start := api.Handlers(ext.EventAgentStart)[0].(func(ext.AgentStartEvent, *ext.Context))
	start(ext.AgentStartEvent{}, api.NewContext())
	require.Len(t, fake.emitted, 1)
	assert.Equal(t, pxb.EvAgentStart, fake.emitted[0].Event)

	input := api.Handlers(ext.EventUserInput)[0].(func(ext.UserInputEvent, *ext.Context) *ext.UserInputResult)
	assert.NotNil(t, input(ext.UserInputEvent{Text: "hi"}, api.NewContext()))
	require.Len(t, fake.intercepts, 1)
	assert.Equal(t, pxb.EvUserInput, fake.intercepts[0].Event)
	assert.Equal(t, "hi", fake.intercepts[0].Prompt)
}
