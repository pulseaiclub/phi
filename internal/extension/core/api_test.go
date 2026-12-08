package core

import (
	"context"
	"encoding/json"
	"iter"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/transport"
)

// fakeTransport is a hand-built Transport with no PXB behind it: the kernel
// must work against the interface alone. Every call is recorded.
type fakeTransport struct {
	tools     []pxb.RegisterTool
	cmds      []pxb.RegisterCommand
	models    []pxb.RegisterModel
	events    map[uint16]struct{}
	intercept map[uint16]struct{}

	sink         transport.HostSink
	calls        []string // CallTool names
	invoked      []string // CallCommand "name args"
	intercepts   []pxb.InterceptReq
	interceptCtx context.Context
	detailCtx    context.Context
	emitted      []pxb.EventNotify
	metas        [][2]string
	replies      []pxb.HostResult
	replyCh      chan pxb.HostResult
	replyOnce    sync.Once
	closed       atomic.Bool
}

var _ transport.Transport = (*fakeTransport)(nil)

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

func (f *fakeTransport) CallToolDetail(ctx context.Context, _ string, _ json.RawMessage) (string, error) {
	f.detailCtx = ctx
	return "detail", nil
}

func (f *fakeTransport) CallCommand(_ context.Context, name, args string) (pxb.CommandResponse, error) {
	f.invoked = append(f.invoked, name+" "+args)
	if args == "fail" {
		return pxb.CommandResponse{Error: "boom"}, nil
	}
	return pxb.CommandResponse{OK: true, Submit: "submit:" + args}, nil
}

func (f *fakeTransport) Intercept(ctx context.Context, req pxb.InterceptReq) (pxb.InterceptResp, error) {
	f.interceptCtx = ctx
	f.intercepts = append(f.intercepts, req)
	return pxb.InterceptResp{}, nil
}

func (*fakeTransport) StreamModel(context.Context, pxb.ModelInvoke) iter.Seq2[pxb.ModelStreamEvent, error] {
	return func(yield func(pxb.ModelStreamEvent, error) bool) {
		yield(pxb.ModelStreamEvent{Type: "done"}, nil)
	}
}

func (f *fakeTransport) Emit(_ context.Context, ev pxb.EventNotify) {
	f.emitted = append(f.emitted, ev)
}

func (f *fakeTransport) PushSessionMeta(_ context.Context, sessionID, cwd string) {
	f.metas = append(f.metas, [2]string{sessionID, cwd})
}

func (f *fakeTransport) ReplyHost(_ context.Context, _ uint32, res pxb.HostResult) {
	f.replies = append(f.replies, res)
	if f.replyCh != nil {
		f.replyOnce.Do(func() { f.replyCh <- res })
	}
}

func (f *fakeTransport) SetHostSink(sink transport.HostSink) { f.sink = sink }

func (f *fakeTransport) Close() error {
	f.closed.Store(true)
	return nil
}

func (f *fakeTransport) Closed() bool { return f.closed.Load() }

func TestTransportSetSelectsByManifest(t *testing.T) {
	d := loader.Extension{Manifest: loader.Manifest{Name: "x"}}
	fake := newFakeTransport()
	factory := transport.FactoryFn(
		func(_ context.Context, got loader.Extension, env StartEnv) (transport.Transport, error) {
			assert.Equal(t, "x", got.Manifest.Name)
			assert.Equal(t, "/logs", env.LogDir)
			assert.Equal(t, "/work", env.Cwd)
			assert.Equal(t, "session", env.SessionID)
			return fake, nil
		},
	)
	env := StartEnv{LogDir: "/logs", Cwd: "/work", SessionID: "session"}
	set := transport.Set{"carrier": factory}
	d.Manifest.Transport = "carrier"
	got, err := set.Start(t.Context(), d, env)
	require.NoError(t, err)
	assert.Same(t, fake, got)

	// A registered factory may also take over the PXB name.
	set[transport.PXB] = factory
	d.Manifest.Transport = ""
	got, err = set.Start(t.Context(), d, env)
	require.NoError(t, err)
	assert.Same(t, fake, got)

	// An unknown name is an error, not a silent fallback.
	d.Manifest.Transport = "typo"
	_, err = set.Start(t.Context(), d, StartEnv{})
	require.ErrorContains(t, err, `extension "x": unknown transport "typo"`)
}

// BuildAPI adapts carrier registrations to host-side handlers: every shim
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
	type detailContextKey struct{}
	detailCtx := context.WithValue(t.Context(), detailContextKey{}, "request")
	assert.Equal(t, "detail", tools[0].DetailFromArgsContext(detailCtx, json.RawMessage(`{}`)))
	assert.Equal(t, "request", fake.detailCtx.Value(detailContextKey{}))
	assert.Equal(t, []string{"ping"}, fake.calls)

	entries := api.CommandEntries()
	require.Len(t, entries, 1)
	assert.True(t, entries[0].NeedsArgs)
	cmd := api.Commands()["go"]
	require.NoError(t, cmd.Handler("now", api.NewContext(t.Context())))
	assert.ErrorContains(t, cmd.Handler("fail", api.NewContext(t.Context())), "boom")
	assert.Equal(t, []string{"go now", "go fail"}, fake.invoked)

	// Only subscribed events get shims, on both the emit and the intercept side.
	assert.Len(t, api.Handlers(ext.EventAgentStart), 1)
	assert.Empty(t, api.Handlers(ext.EventSessionStart))
	assert.Len(t, api.Handlers(ext.EventUserInput), 1)
	assert.Empty(t, api.Handlers(ext.EventToolCall))

	start := api.Handlers(ext.EventAgentStart)[0].(func(ext.AgentStartEvent, *ext.Context))
	start(ext.AgentStartEvent{}, api.NewContext(t.Context()))
	require.Len(t, fake.emitted, 1)
	assert.Equal(t, pxb.EvAgentStart, fake.emitted[0].Event)

	input := api.Handlers(ext.EventUserInput)[0].(func(ext.UserInputEvent, *ext.Context) *ext.UserInputResult)
	inputCtx := context.WithValue(t.Context(), detailContextKey{}, "intercept")
	assert.NotNil(t, input(ext.UserInputEvent{Text: "hi"}, api.NewContext(inputCtx)))
	require.Len(t, fake.intercepts, 1)
	assert.Equal(t, pxb.EvUserInput, fake.intercepts[0].Event)
	assert.Equal(t, "hi", fake.intercepts[0].Prompt)
	assert.Equal(t, "intercept", fake.interceptCtx.Value(detailContextKey{}))
}
