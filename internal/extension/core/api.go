package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/extension/transport"
)

// BuildAPI installs shim handlers onto api from the transport's registrations:
// every tool, command and subscribed event forwards through tr, so the API is
// the same for every carrier. name is the extension name, for diagnostics.
func BuildAPI(api *ext.API, name string, tr transport.Transport) {
	for _, t := range tr.Tools() {
		toolName := t.Name
		var params map[string]any
		if len(t.SchemaJSON) > 0 {
			_ = json.Unmarshal(t.SchemaJSON, &params)
		}
		var detailFn func(context.Context, json.RawMessage) string
		if t.HasDetail {
			detailFn = func(ctx context.Context, args json.RawMessage) string {
				d, err := tr.CallToolDetail(ctx, toolName, args)
				if err != nil {
					return ""
				}
				return d
			}
		}
		api.RegisterTool(ext.Tool{
			Name:                  toolName,
			Description:           t.Description,
			Parameters:            params,
			DetailFromArgsContext: detailFn,
			Readable:              t.Readable,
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
			Handler: func(args string, ctx *ext.Context) error {
				resp, err := tr.CallCommand(ctx.Context, cmdName, args)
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
func registerInterceptShims(api *ext.API, name string, tr transport.Transport) {
	on := func(code uint16, event string, handler any) {
		if tr.WantsIntercept(code) {
			api.On(event, handler)
		}
	}
	on(pxb.EvToolCall, ext.EventToolCall, func(ev ext.ToolCallEvent, ctx *ext.Context) *ext.ToolCallResult {
		resp, err := tr.Intercept(ctx.Context, pxb.InterceptReq{
			Event: pxb.EvToolCall, ToolName: ev.ToolName, ToolCallID: ev.ToolCallID, Input: ev.Input,
		})
		if err != nil {
			debuglog.Logf("extension %q: tool_call intercept: %v", name, err)
			return nil
		}
		return &ext.ToolCallResult{Block: resp.Block, Reason: resp.Reason, Input: resp.Input, Context: resp.Context}
	})
	on(pxb.EvToolResult, ext.EventToolResult, func(ev ext.ToolResultEvent, ctx *ext.Context) *ext.ToolResultResult {
		resp, err := tr.Intercept(ctx.Context, pxb.InterceptReq{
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
		func(ev ext.SessionBeforeSwitchEvent, ctx *ext.Context) *ext.SessionBeforeSwitchResult {
			resp, err := tr.Intercept(ctx.Context, pxb.InterceptReq{
				Event: pxb.EvSessionBeforeSwitch, Reason: ev.Reason, TargetID: ev.TargetSessionID,
			})
			if err != nil {
				return nil
			}
			return &ext.SessionBeforeSwitchResult{Cancel: resp.Cancel, Reason: resp.Reason, Toast: resp.Toast}
		})
	on(pxb.EvBeforeAgentStart, ext.EventBeforeAgentStart,
		func(ev ext.BeforeAgentStartEvent, ctx *ext.Context) *ext.BeforeAgentStartResult {
			resp, err := tr.Intercept(ctx.Context, pxb.InterceptReq{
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
	on(pxb.EvUserInput, ext.EventUserInput, func(ev ext.UserInputEvent, ctx *ext.Context) *ext.UserInputResult {
		resp, err := tr.Intercept(ctx.Context, pxb.InterceptReq{
			Event: pxb.EvUserInput, Prompt: ev.Text,
		})
		if err != nil {
			return nil
		}
		return &ext.UserInputResult{Handled: resp.Handled, Text: resp.Prompt, Reason: resp.Reason}
	})
}

// registerEventShims forwards fire-and-forget lifecycle events to the extension.
func registerEventShims(api *ext.API, tr transport.Transport) {
	on := func(code uint16, event string, handler any) {
		if tr.WantsEvent(code) {
			api.On(event, handler)
		}
	}
	on(pxb.EvSessionStart, ext.EventSessionStart, func(ev ext.SessionStartEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{
			Event: pxb.EvSessionStart, Reason: ev.Reason, PreviousSessionID: ev.PreviousSessionID,
		})
	})
	on(pxb.EvSessionShutdown, ext.EventSessionShutdown, func(ev ext.SessionShutdownEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{
			Event:           pxb.EvSessionShutdown,
			Reason:          ev.Reason,
			TargetSessionID: ev.TargetSessionID,
		})
	})
	on(pxb.EvSessionCompact, ext.EventSessionCompact, func(ev ext.SessionCompactEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{Event: pxb.EvSessionCompact, Reason: ev.Reason})
	})
	on(pxb.EvAgentStart, ext.EventAgentStart, func(_ ext.AgentStartEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{Event: pxb.EvAgentStart})
	})
	on(pxb.EvAgentEnd, ext.EventAgentEnd, func(_ ext.AgentEndEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{Event: pxb.EvAgentEnd})
	})
	on(pxb.EvTurnStart, ext.EventTurnStart, func(ev ext.TurnStartEvent, ctx *ext.Context) {
		//nolint:gosec // G115: turn index is a small session counter
		tr.Emit(ctx.Context, pxb.EventNotify{Event: pxb.EvTurnStart, TurnIndex: uint32(ev.TurnIndex)})
	})
	on(pxb.EvTurnEnd, ext.EventTurnEnd, func(ev ext.TurnEndEvent, ctx *ext.Context) {
		//nolint:gosec // G115: turn index is a small session counter
		tr.Emit(ctx.Context, pxb.EventNotify{Event: pxb.EvTurnEnd, TurnIndex: uint32(ev.TurnIndex)})
	})
	on(pxb.EvToolExecStart, ext.EventToolExecutionStart, func(ev ext.ToolExecutionStartEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{
			Event:      pxb.EvToolExecStart,
			ToolName:   ev.ToolName,
			ToolCallID: ev.ToolCallID,
			Input:      ev.Args,
		})
	})
	on(pxb.EvToolExecEnd, ext.EventToolExecutionEnd, func(ev ext.ToolExecutionEndEvent, ctx *ext.Context) {
		tr.Emit(ctx.Context, pxb.EventNotify{
			Event:      pxb.EvToolExecEnd,
			ToolName:   ev.ToolName,
			ToolCallID: ev.ToolCallID,
			IsError:    ev.IsError,
		})
	})
}
