package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/extension/loader"
)

// TransportPXB names the default carrier in phi.yaml: a PXB subprocess over
// stdin/stdout. An empty transport means the same.
const TransportPXB = "pxb"

// Transport is one live connection to an extension, whatever carries the
// frames. *Proc speaks PXB over a subprocess's stdio; another carrier (HTTP,
// ...) implements the same methods. The Fiber and the Runner only ever see
// this interface, so adding a carrier is a new implementation plus a
// TransportFactory — not a change to the kernel.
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
	Emit(ev pxb.EventNotify)
	PushSessionMeta(sessionID, cwd string)
	ReplyHost(id uint32, res pxb.HostResult)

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

// TransportFactory starts the Transport for one discovered extension. env
// carries the log dir and the session context the extension is told about.
// Start must return a live transport on success and a nil transport on error.
type TransportFactory interface {
	Start(ctx context.Context, d loader.Discovered, env StartEnv) (Transport, error)
}

// TransportFactoryFn adapts a function to TransportFactory.
type TransportFactoryFn func(ctx context.Context, d loader.Discovered, env StartEnv) (Transport, error)

// Start implements TransportFactory.
func (fn TransportFactoryFn) Start(ctx context.Context, d loader.Discovered, env StartEnv) (Transport, error) {
	return fn(ctx, d, env)
}

// TransportSet is a TransportFactory that selects by the manifest's transport
// name. PXB is always available, so the zero value is a valid set. An unknown
// name is an error: a typo in phi.yaml must not silently start another carrier.
type TransportSet map[string]TransportFactory

// Start implements TransportFactory.
func (s TransportSet) Start(ctx context.Context, d loader.Discovered, env StartEnv) (Transport, error) {
	name := d.Manifest.Transport
	if name == "" {
		name = TransportPXB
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
	if name == TransportPXB {
		proc, err := StartProc(ctx, d.Manifest, d.Path, env.LogDir, env.Cwd, env.SessionID)
		if err != nil {
			return nil, err
		}
		return proc, nil
	}
	return nil, fmt.Errorf("extension %q: unknown transport %q", d.Manifest.Name, name)
}

// BuildAPI installs shim handlers onto api from the transport's registrations:
// every tool, command and subscribed event forwards through tr, so the API is
// the same for every carrier. name is the extension name, for diagnostics.
func BuildAPI(api *ext.API, name string, tr Transport) {
	if api == nil || tr == nil {
		return
	}
	for _, t := range tr.Tools() {
		toolName := t.Name
		var params map[string]any
		if len(t.SchemaJSON) > 0 {
			_ = json.Unmarshal(t.SchemaJSON, &params)
		}
		var detailFn func(json.RawMessage) string
		if t.HasDetail {
			detailFn = func(args json.RawMessage) string {
				d, err := tr.CallToolDetail(context.Background(), toolName, args)
				if err != nil {
					return ""
				}
				return d
			}
		}
		api.RegisterTool(ext.Tool{
			Name:           toolName,
			Description:    t.Description,
			Parameters:     params,
			DetailFromArgs: detailFn,
			Readable:       t.Readable,
			Execute: func(ctx context.Context, args json.RawMessage) (ext.ToolResult, error) {
				return tr.CallTool(ctx, toolName, args)
			},
		})
	}
	for _, c := range tr.Commands() {
		cmdName := c.Name
		api.RegisterCommand(cmdName, ext.Command{
			Description: c.Description,
			NeedsArgs:   c.NeedsArgs,
			Handler: func(args string, _ *ext.Context) error {
				resp, err := tr.CallCommand(context.Background(), cmdName, args)
				if err != nil {
					return err
				}
				if !resp.OK {
					if resp.Error != "" {
						return errors.New(resp.Error)
					}
					return fmt.Errorf("extension command %q failed", cmdName)
				}
				return nil
			},
		})
	}
	registerInterceptShims(api, name, tr)
	registerEventShims(api, tr)
}

// registerInterceptShims forwards subscribed events through the extension's intercept hook.
func registerInterceptShims(api *ext.API, name string, tr Transport) {
	on := func(code uint16, event string, handler any) {
		if tr.WantsIntercept(code) {
			api.On(event, handler)
		}
	}
	on(pxb.EvToolCall, ext.EventToolCall, func(ev ext.ToolCallEvent, _ *ext.Context) *ext.ToolCallResult {
		resp, err := tr.Intercept(context.Background(), pxb.InterceptReq{
			Event: pxb.EvToolCall, ToolName: ev.ToolName, ToolCallID: ev.ToolCallID, Input: ev.Input,
		})
		if err != nil {
			debuglog.Logf("extension %q: tool_call intercept: %v", name, err)
			return nil
		}
		return &ext.ToolCallResult{Block: resp.Block, Reason: resp.Reason, Input: resp.Input, Context: resp.Context}
	})
	on(pxb.EvToolResult, ext.EventToolResult, func(ev ext.ToolResultEvent, _ *ext.Context) *ext.ToolResultResult {
		resp, err := tr.Intercept(context.Background(), pxb.InterceptReq{
			Event: pxb.EvToolResult, ToolName: ev.ToolName, ToolCallID: ev.ToolCallID,
			Input: ev.Input, Content: ev.Content, IsError: ev.IsError, ErrText: ev.Err,
		})
		if err != nil {
			debuglog.Logf("extension %q: tool_result intercept: %v", name, err)
			return nil
		}
		return &ext.ToolResultResult{
			Content: resp.Content,
			Context: resp.Context,
			Stop:    resp.Stop,
			Reason:  resp.Reason,
		}
	})
	on(pxb.EvSessionBeforeSwitch, ext.EventSessionBeforeSwitch,
		func(ev ext.SessionBeforeSwitchEvent, _ *ext.Context) *ext.SessionBeforeSwitchResult {
			resp, err := tr.Intercept(context.Background(), pxb.InterceptReq{
				Event: pxb.EvSessionBeforeSwitch, Reason: ev.Reason, TargetID: ev.TargetSessionID,
			})
			if err != nil {
				return nil
			}
			return &ext.SessionBeforeSwitchResult{Cancel: resp.Cancel, Reason: resp.Reason, Toast: resp.Toast}
		})
	on(pxb.EvBeforeAgentStart, ext.EventBeforeAgentStart,
		func(ev ext.BeforeAgentStartEvent, _ *ext.Context) *ext.BeforeAgentStartResult {
			resp, err := tr.Intercept(context.Background(), pxb.InterceptReq{
				Event: pxb.EvBeforeAgentStart, Prompt: ev.Prompt,
			})
			if err != nil {
				return nil
			}
			return &ext.BeforeAgentStartResult{
				Prompt:             resp.Prompt,
				SystemPromptAppend: resp.SystemPromptAppend,
			}
		})
	on(pxb.EvUserInput, ext.EventUserInput, func(ev ext.UserInputEvent, _ *ext.Context) *ext.UserInputResult {
		resp, err := tr.Intercept(context.Background(), pxb.InterceptReq{
			Event: pxb.EvUserInput, Prompt: ev.Text,
		})
		if err != nil {
			return nil
		}
		return &ext.UserInputResult{Handled: resp.Handled, Text: resp.Prompt, Reason: resp.Reason}
	})
}

// registerEventShims forwards fire-and-forget lifecycle events to the extension.
func registerEventShims(api *ext.API, tr Transport) {
	on := func(code uint16, event string, handler any) {
		if tr.WantsEvent(code) {
			api.On(event, handler)
		}
	}
	on(pxb.EvSessionStart, ext.EventSessionStart, func(ev ext.SessionStartEvent, _ *ext.Context) {
		tr.Emit(pxb.EventNotify{Event: pxb.EvSessionStart, Reason: ev.Reason, PreviousSessionID: ev.PreviousSessionID})
	})
	on(pxb.EvSessionShutdown, ext.EventSessionShutdown, func(ev ext.SessionShutdownEvent, _ *ext.Context) {
		tr.Emit(pxb.EventNotify{
			Event:           pxb.EvSessionShutdown,
			Reason:          ev.Reason,
			TargetSessionID: ev.TargetSessionID,
		})
	})
	on(pxb.EvSessionCompact, ext.EventSessionCompact, func(ev ext.SessionCompactEvent, _ *ext.Context) {
		tr.Emit(pxb.EventNotify{Event: pxb.EvSessionCompact, Reason: ev.Reason})
	})
	on(pxb.EvAgentStart, ext.EventAgentStart, func(ext.AgentStartEvent, *ext.Context) {
		tr.Emit(pxb.EventNotify{Event: pxb.EvAgentStart})
	})
	on(pxb.EvAgentEnd, ext.EventAgentEnd, func(ext.AgentEndEvent, *ext.Context) {
		tr.Emit(pxb.EventNotify{Event: pxb.EvAgentEnd})
	})
	on(pxb.EvTurnStart, ext.EventTurnStart, func(ev ext.TurnStartEvent, _ *ext.Context) {
		//nolint:gosec // G115: turn index is a small session counter
		tr.Emit(pxb.EventNotify{Event: pxb.EvTurnStart, TurnIndex: uint32(ev.TurnIndex)})
	})
	on(pxb.EvTurnEnd, ext.EventTurnEnd, func(ev ext.TurnEndEvent, _ *ext.Context) {
		//nolint:gosec // G115: turn index is a small session counter
		tr.Emit(pxb.EventNotify{Event: pxb.EvTurnEnd, TurnIndex: uint32(ev.TurnIndex)})
	})
	on(pxb.EvToolExecStart, ext.EventToolExecutionStart, func(ev ext.ToolExecutionStartEvent, _ *ext.Context) {
		tr.Emit(pxb.EventNotify{
			Event:      pxb.EvToolExecStart,
			ToolName:   ev.ToolName,
			ToolCallID: ev.ToolCallID,
			Input:      ev.Args,
		})
	})
	on(pxb.EvToolExecEnd, ext.EventToolExecutionEnd, func(ev ext.ToolExecutionEndEvent, _ *ext.Context) {
		tr.Emit(pxb.EventNotify{
			Event:      pxb.EvToolExecEnd,
			ToolName:   ev.ToolName,
			ToolCallID: ev.ToolCallID,
			IsError:    ev.IsError,
		})
	})
}
