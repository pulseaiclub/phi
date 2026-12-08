// Package transport defines the carrier-independent extension connection and
// the factories that create one for a discovered extension.
package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// PXB names the default carrier in phi.yaml: a PXB subprocess over stdio.
// An empty transport means the same.
const PXB = "pxb"

// Transport is one live connection to an extension, whatever carries the
// frames. stdio.Transport speaks PXB over a subprocess's stdio; another carrier
// (HTTP, ...) implements the same methods. The Fiber and the Runner only see
// this interface, so adding a carrier is a new implementation plus a
// Factory — not a change to the kernel.
//
// Implementations must be safe for concurrent use: RPC callers, the inbound
// side and lifecycle operations overlap on a live transport.
type Transport interface {
	// Registrations, settled once the transport is up (after the handshake).
	Tools() []pxb.RegisterTool
	Commands() []pxb.RegisterCommand
	Models() []pxb.RegisterModel
	HasCommand(name string) bool
	WantsEvent(code uint16) bool
	WantsIntercept(code uint16) bool

	// Request/response calls.
	CallTool(ctx context.Context, name string, args json.RawMessage) (ext.ToolResult, error)
	CallToolDetail(ctx context.Context, name string, args json.RawMessage) (string, error)
	CallCommand(ctx context.Context, name, args string) (pxb.CommandResponse, error)
	Intercept(ctx context.Context, req pxb.InterceptReq) (pxb.InterceptResp, error)
	StreamModel(ctx context.Context, req pxb.ModelInvoke) iter.Seq2[pxb.ModelStreamEvent, error]

	// One-way pushes.
	Emit(ctx context.Context, ev pxb.EventNotify)
	PushSessionMeta(ctx context.Context, sessionID, cwd string)
	ReplyHost(ctx context.Context, id uint32, res pxb.HostResult)

	// SetHostSink installs the receiver for frames the extension sends on its
	// own initiative (notifications, host requests). Without a sink those
	// frames are dropped.
	SetHostSink(sink HostSink)

	// Lifecycle.
	Close() error
	Closed() bool
}

// HostSink receives frames the extension sends on its own initiative instead of
// as an RPC reply: notifications and host requests (confirm, send_user_message).
// Without a sink those frames are dropped.
type HostSink interface {
	Notify(pxb.NotifyMsg)
	HostRequest(id uint32, hasID bool, req pxb.HostRequest)
}

// StartEnv is everything a factory needs to start a transport: where to write
// the child's log and the session context the extension is told about.
type StartEnv struct {
	LogDir     string
	Cwd        string
	SessionID  string
	Transports Set
}

// Factory starts the Transport for one discovered extension. env
// carries the log dir and the session context the extension is told about.
// Start must return a live transport on success and a nil transport on error.
type Factory interface {
	Start(ctx context.Context, d loader.Extension, env StartEnv) (Transport, error)
}

// FactoryFn adapts a function to Factory.
type FactoryFn func(ctx context.Context, d loader.Extension, env StartEnv) (Transport, error)

// Start implements Factory.
func (fn FactoryFn) Start(ctx context.Context, d loader.Extension, env StartEnv) (Transport, error) {
	return fn(ctx, d, env)
}

// Set selects a factory by the manifest's transport name. An empty
// name selects "pxb". An unknown name is an error: a typo in phi.yaml must not
// silently start another carrier. The host installs the default PXB factory.
type Set map[string]Factory

// Start implements Factory.
func (s Set) Start(ctx context.Context, d loader.Extension, env StartEnv) (Transport, error) {
	name := d.Manifest.Transport
	if name == "" {
		name = PXB
	}
	if f, ok := s[name]; ok {
		tr, err := f.Start(ctx, d, env)
		if err != nil {
			return nil, err
		}
		if tr == nil {
			return nil, fmt.Errorf("extension %q: factory for %q returned a nil transport", d.Manifest.Name, name)
		}
		return tr, nil
	}
	return nil, fmt.Errorf("extension %q: unknown transport %q", d.Manifest.Name, name)
}
