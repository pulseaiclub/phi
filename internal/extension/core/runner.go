package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/extension/loader"
	"github.com/pulseaiclub/phi/internal/extension/transport"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/pxb"
	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/tools/tooldef"
	"github.com/pulseaiclub/phi/internal/util"
)

const maxContextBytes = 4 * 1024

// NewRunner returns an empty runner rooted at logDir. Callers that own initial
// host state should use NewRunnerWithHost.
func NewRunner(logDir string) *Runner {
	return NewRunnerWithHost(logDir, HostConfig{})
}

type HostConfig struct {
	Context   context.Context
	Host      ext.HostOpts
	BaseTools []tooldef.Tool
	OnChange  func()
	OnPrompt  func(runner *Runner, sessionID, text string)
	// Transports selects the carrier per manifest; the host supplies defaults.
	Transports transport.Set
}

// NewRunnerWithHost returns a runner with its initial host state installed.
func NewRunnerWithHost(logDir string, cfg HostConfig) *Runner {
	host := cfg.Host
	if cfg.Context == nil {
		cfg.Context = context.Background()
	}
	if host.UI == nil {
		// The kernel never branches on a missing UI: a host without an
		// interactive surface still gets a deny-by-default one.
		host.UI = ext.NopUI{}
	}
	r := &Runner{
		fibers:     make(map[string]*Fiber),
		logDir:     logDir,
		ui:         host.UI,
		cwd:        host.Cwd,
		session:    host.SessionID,
		hasUI:      host.HasUI,
		baseTools:  append([]tooldef.Tool(nil), cfg.BaseTools...),
		onPrompt:   cfg.OnPrompt,
		onChange:   cfg.OnChange,
		transports: cfg.Transports,
		ctx:        cfg.Context,
	}
	if host.GetActiveTools == nil {
		host.GetActiveTools = func() []string {
			return toolNames(r.snapshot().activeTools)
		}
	}
	if host.SetActiveTools == nil {
		host.SetActiveTools = r.SetActiveTools
	}
	if host.GetAllTools == nil {
		host.GetAllTools = func() []ext.ToolInfo {
			return r.snapshot().tools
		}
	}
	r.host = host
	return r
}

// AddFiberInitial wires and registers a fiber without notifying the host. The
// initial topology is delivered by the completed Load call, before the host is ready.
func (r *Runner) AddFiberInitial(f *Fiber) {
	if r == nil {
		return
	}
	r.wire(f, r.hostOpts())
	r.mu.Lock()
	r.fibers[f.ID] = f
	r.invalidateLocked()
	r.mu.Unlock()
}

// Runner holds loaded extensions and dispatches events.
// A nil *Runner is safe and is a no-op.
//
// mu guards the topology (fibers, warns, host opts, tool config) and the cached
// read model in view. Mutating operations that block on a transport (start,
// close, handshake) hold only the fiber's own operation lock, never mu — the
// write paths below snapshot what they need and do the I/O outside the lock.
type Runner struct {
	ctx        context.Context
	mu         sync.RWMutex
	fibers     map[string]*Fiber // key: extension name
	view       *model            // cached read model; nil = rebuild from fibers
	transports transport.Set     // carrier selection for new transports
	ui         ext.UI
	cwd        string
	session    string
	hasUI      bool
	logDir     string

	baseTools   []tooldef.Tool
	activeNames map[string]bool // nil = all active
	host        ext.HostOpts    // UI is never nil: the constructor fills in ext.NopUI

	onChange func()
	onPrompt func(*Runner, string, string)
}

// notifyChange runs the topology hook, if any.
func (r *Runner) notifyChange() {
	if r != nil && r.onChange != nil {
		r.onChange()
	}
}

// Close shuts down every extension transport.
func (r *Runner) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	fibers := r.fiberListLocked()
	r.fibers = nil
	r.invalidateLocked()
	r.mu.Unlock()
	for _, f := range fibers {
		_ = f.Unload()
	}
}

// Loaded returns discovered extensions that were loaded, in name order.
func (r *Runner) Loaded() []loader.Extension {
	if r == nil {
		return nil
	}
	names := r.Names()
	out := make([]loader.Extension, 0, len(names))
	for _, name := range names {
		if f := r.Fiber(name); f != nil {
			out = append(out, f.Extension)
		}
	}
	return out
}

// wire connects the host side of one fiber: the API receives the host opts and
// the transport receives the frame sink that forwards Notify / host requests.
// Every path that produces a live transport — initial load, hot swap, resume —
// funnels through here, so a swapped-in transport can never come up unwired.
func (r *Runner) wire(f *Fiber, opts ext.HostOpts) {
	if r.onPrompt != nil {
		// Keep the origin from this binding even if SetMeta rewires the fiber before delivery.
		sessionID := opts.SessionID
		opts.SendUserMessage = func(text string) { r.onPrompt(r, sessionID, text) }
	}
	if api := f.API(); api != nil {
		api.BindHost(opts)
	}
	if tr := f.Transport(); tr != nil {
		tr.SetHostSink(transportSink{runner: r, transport: tr, ui: opts.UI, sendUser: opts.SendUserMessage})
	}
}

// hostOpts snapshots the bound host options.
func (r *Runner) hostOpts() ext.HostOpts {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.host
}

// SetActiveTools restricts the tool set exposed to the agent (nil = all).
func (r *Runner) SetActiveTools(names []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activeNames = make(map[string]bool, len(names))
	for _, n := range names {
		r.activeNames[n] = true
	}
	r.invalidateLocked()
}

func toolNames(infos []ext.ToolInfo) []string {
	out := make([]string, len(infos))
	for i, info := range infos {
		out[i] = info.Name
	}
	return out
}

// transportSink is the sink a Transport uses to hand spontaneous frames back
// to the host: notifications turn into UI effects, host requests get answered.
type transportSink struct {
	runner    *Runner
	transport transport.Transport
	ui        ext.UI
	sendUser  func(string)
}

func (s transportSink) Notify(n pxb.NotifyMsg) {
	if n.Message != "" {
		kind := n.Level
		if kind == "" {
			kind = "info"
		}
		s.ui.Notify(n.Message, kind)
	}
	if n.StatusSet {
		s.ui.SetStatus("", n.Status)
	}
}

func (s transportSink) HostRequest(id uint32, hasID bool, req pxb.HostRequest) {
	s.runner.handleHostRequest(s.transport, id, hasID, req, s.ui, s.sendUser)
}

func (*Runner) handleHostRequest(
	tr transport.Transport,
	id uint32,
	hasID bool,
	req pxb.HostRequest,
	ui ext.UI,
	sendUser func(string),
) {
	switch req.Method {
	case "send_user_message":
		if sendUser != nil && req.Arg != "" {
			sendUser(req.Arg)
		}
		if hasID {
			tr.ReplyHost(s.runner.ctx, id, pxb.HostResult{OK: true})
		}
	case "confirm":
		go func() {
			var cr ext.ConfirmRequest
			if req.Arg != "" {
				_ = json.Unmarshal([]byte(req.Arg), &cr)
			}
			if cr.Title == "" && cr.Message == "" {
				cr.Message = req.Arg
			}
			reply := ui.ConfirmOpts(cr)
			if hasID {
				tr.ReplyHost(s.runner.ctx, id, pxb.HostResult{OK: reply.OK})
			}
		}()
	case "select":
		go func() {
			var sr ext.SelectRequest
			if err := json.Unmarshal([]byte(req.Arg), &sr); err != nil || len(sr.Options) == 0 {
				replyHostResult(s.runner.ctx, tr, id, hasID, false, "bad select request", "")
				return
			}
			reply := ui.Select(sr)
			body, _ := json.Marshal(reply)
			replyHostResult(s.runner.ctx, tr, id, hasID, reply.OK, "", string(body))
		}()
	case "input":
		go func() {
			var ir ext.InputRequest
			if err := json.Unmarshal([]byte(req.Arg), &ir); err != nil {
				replyHostResult(s.runner.ctx, tr, id, hasID, false, "bad input request", "")
				return
			}
			reply := ui.Input(ir)
			body, _ := json.Marshal(reply)
			replyHostResult(s.runner.ctx, tr, id, hasID, reply.OK, "", string(body))
		}()
	case "progress":
		var pr ext.ProgressRequest
		if err := json.Unmarshal([]byte(req.Arg), &pr); err == nil {
			ui.Progress(pr)
		} else {
			debuglog.Logf("extension: malformed progress request: %v", err)
		}
		if hasID {
			tr.ReplyHost(s.runner.ctx, id, pxb.HostResult{OK: true})
		}
	default:
		debuglog.Logf("extension: unknown host request %q", req.Method)
		if hasID {
			tr.ReplyHost(s.runner.ctx, id, pxb.HostResult{OK: false, Error: "unknown method"})
		}
	}
}

// replyHostResult sends a typed HostRequest result when the extension asked for
// one. ID-less fire-and-forget notifications have nothing to reply to.
func replyHostResult(ctx context.Context, tr transport.Transport, id uint32, hasID, ok bool, errText, body string) {
	if !hasID {
		return
	}
	tr.ReplyHost(ctx, id, pxb.HostResult{OK: ok, Error: errText, Body: body})
}

// SetMeta updates cwd/session on bound APIs and pushes to every transport.
func (r *Runner) SetMeta(sessionID, cwd string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.session = sessionID
	r.cwd = cwd
	r.host.SessionID = sessionID
	r.host.Cwd = cwd
	opts := r.host
	fibers := r.fiberListLocked()
	r.mu.Unlock()

	// Pipe writes stay outside the lock: a wedged child must not stall the
	// read paths.
	for _, f := range fibers {
		r.wire(f, opts)
		if tr := f.Transport(); tr != nil {
			tr.PushSessionMeta(r.ctx, sessionID, cwd)
		}
	}
}

// SetBaseTools records built-in tools for GetAllTools / active filtering.
func (r *Runner) SetBaseTools(base []tooldef.Tool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.baseTools = append([]tooldef.Tool(nil), base...)
	r.invalidateLocked()
}

// ExtensionTools converts registered extension tools to tooldef.Tool.
// The result is cached and must be treated as read-only.
func (r *Runner) ExtensionTools() []tooldef.Tool {
	if r == nil {
		return nil
	}
	return r.snapshot().extTools
}

func toolFromDef(def ext.Tool) tooldef.Tool {
	params := schemaFromMap(def.Parameters)
	exec := def.Execute
	return tooldef.Tool{
		Definition: core.ToolDefinition{
			Name:        def.Name,
			Description: def.Description,
			Params:      params,
			Readable:    def.Readable,
		},
		DetailFromArgs:        def.DetailFromArgs,
		DetailFromArgsContext: def.DetailFromArgsContext,
		Run: func(ctx context.Context, input json.RawMessage) (tooldef.Result, error) {
			res, err := exec(ctx, input)
			if err != nil {
				return tooldef.Result{}, err
			}
			out := res.Output
			if out == "" {
				out = res.Content
			}
			return tooldef.Result{Content: res.Content, Detail: res.Detail, Output: out, Expanded: res.Expanded}, nil
		},
	}
}

func schemaFromMap(m map[string]any) *core.FunctionParameters {
	if m == nil {
		return &core.FunctionParameters{Type: "object", Properties: core.Object{}}
	}
	fp := &core.FunctionParameters{Type: "object", Properties: core.Object{}}
	if t, ok := m["type"].(string); ok && t != "" {
		fp.Type = t
	}
	if props, ok := m["properties"].(map[string]any); ok {
		fp.Properties = props
	}
	switch req := m["required"].(type) {
	case []string:
		fp.Required = req
	case []any:
		for _, v := range req {
			if s, ok := v.(string); ok {
				fp.Required = append(fp.Required, s)
			}
		}
	}
	return fp
}

// CommandEntries lists slash commands from all extensions.
// The result is cached and must be treated as read-only.
func (r *Runner) CommandEntries() []ext.CommandEntry {
	if r == nil {
		return nil
	}
	return r.snapshot().commands
}

// CommandOutcome is returned from RunCommand for host UI side effects.
type CommandOutcome struct {
	Submit string
}

// RunCommand invokes a registered slash command.
func (r *Runner) RunCommand(ctx context.Context, name, args string) (CommandOutcome, error) {
	if r == nil {
		return CommandOutcome{}, errors.New("extension: no runner")
	}
	fibers := r.fiberList()
	for _, f := range fibers {
		tr := f.Transport()
		if tr != nil && tr.HasCommand(name) {
			resp, err := tr.CallCommand(ctx, name, args)
			if err != nil {
				return CommandOutcome{}, err
			}
			if !resp.OK {
				if resp.Error != "" {
					return CommandOutcome{}, errors.New(resp.Error)
				}
				return CommandOutcome{}, fmt.Errorf("extension command %q failed", name)
			}
			return CommandOutcome{Submit: resp.Submit}, nil
		}
	}

	for _, f := range fibers {
		api := f.API()
		if api == nil {
			continue
		}
		cmds := api.Commands()
		cmd, ok := cmds[name]
		if !ok {
			continue
		}
		return CommandOutcome{}, cmd.Handler(args, api.NewContext(ctx))
	}
	return CommandOutcome{}, fmt.Errorf("extension: command %q not found", name)
}

// PreTool runs tool_call handlers serially. First block wins; input rewrites chain.
func (r *Runner) PreTool(
	ctx context.Context,
	toolName, toolCallID string,
	input json.RawMessage,
) (json.RawMessage, bool, string, string) {
	if r == nil {
		return input, false, "", ""
	}
	ev := ext.ToolCallEvent{ToolName: toolName, ToolCallID: toolCallID, Input: input}
	var contexts []string
	for _, h := range r.handlers(ext.EventToolCall) {
		if ctx.Err() != nil {
			break
		}
		res := callToolCall(h, ev, r.context(ctx))
		if res == nil {
			continue
		}
		if len(res.Input) > 0 {
			ev.Input = res.Input
		}
		if res.Context != "" {
			contexts = append(contexts, res.Context)
		}
		if res.Block {
			return ev.Input, true, res.Reason, util.TruncateBytes(strings.Join(contexts, "\n"), maxContextBytes, "")
		}
	}
	return ev.Input, false, "", util.TruncateBytes(strings.Join(contexts, "\n"), maxContextBytes, "")
}

// PostTool runs tool_result handlers.
func (r *Runner) PostTool(
	ctx context.Context,
	toolName, toolCallID string,
	input json.RawMessage,
	content string,
	isError bool,
	errText string,
) (string, string, bool, string) {
	if r == nil {
		return content, "", false, ""
	}
	ev := ext.ToolResultEvent{
		ToolName:   toolName,
		ToolCallID: toolCallID,
		Input:      input,
		Content:    content,
		IsError:    isError,
		Err:        errText,
	}
	var (
		contexts []string
		stop     bool
		reason   string
		out      = content
	)
	for _, h := range r.handlers(ext.EventToolResult) {
		if ctx.Err() != nil {
			break
		}
		res := callToolResult(h, ev, r.context(ctx))
		if res == nil {
			continue
		}
		if res.Content != "" {
			out = res.Content
			ev.Content = out
		}
		if res.Context != "" {
			contexts = append(contexts, res.Context)
		}
		if res.Stop {
			stop = true
			reason = res.Reason
		}
	}
	return out, util.TruncateBytes(strings.Join(contexts, "\n"), maxContextBytes, ""), stop, reason
}

// EmitSessionStart notifies session_start handlers.
func (r *Runner) EmitSessionStart(ctx context.Context, ev ext.SessionStartEvent) ext.SessionEffects {
	return r.emitSession(ctx, ext.EventSessionStart, ev)
}

// EmitSessionShutdown notifies session_shutdown handlers.
func (r *Runner) EmitSessionShutdown(ctx context.Context, ev ext.SessionShutdownEvent) ext.SessionEffects {
	return r.emitSession(ctx, ext.EventSessionShutdown, ev)
}

// EmitSessionBeforeSwitch runs before_switch; cancel if any handler cancels.
func (r *Runner) EmitSessionBeforeSwitch(ctx context.Context, ev ext.SessionBeforeSwitchEvent) ext.SessionEffects {
	if r == nil {
		return ext.SessionEffects{}
	}
	var effects ext.SessionEffects
	for _, h := range r.handlers(ext.EventSessionBeforeSwitch) {
		res := callSessionBeforeSwitch(h, ev, r.context(ctx))
		if res == nil {
			continue
		}
		if res.Toast != "" {
			effects.Toast = res.Toast
		}
		if res.Cancel {
			effects.Denied = true
			effects.Reason = res.Reason
			return effects
		}
	}
	return effects
}

func (r *Runner) emitSession(ctx context.Context, event string, payload any) ext.SessionEffects {
	if r == nil {
		return ext.SessionEffects{}
	}
	var effects ext.SessionEffects
	for _, h := range r.handlers(event) {
		callNotify(h, payload, r.context(ctx))
	}
	return effects
}

// EmitAgentStart / EmitAgentEnd / EmitTurn* / EmitToolExecution* are fire-and-forget.
func (r *Runner) EmitAgentStart(ctx context.Context) {
	r.emitNotify(ctx, ext.EventAgentStart, ext.AgentStartEvent{})
}

func (r *Runner) EmitAgentEnd(ctx context.Context) {
	r.emitNotify(ctx, ext.EventAgentEnd, ext.AgentEndEvent{})
}

func (r *Runner) EmitTurnStart(ctx context.Context, idx int) {
	r.emitNotify(ctx, ext.EventTurnStart, ext.TurnStartEvent{TurnIndex: idx})
}

func (r *Runner) EmitTurnEnd(ctx context.Context, idx int) {
	r.emitNotify(ctx, ext.EventTurnEnd, ext.TurnEndEvent{TurnIndex: idx})
}

func (r *Runner) EmitToolExecutionStart(ctx context.Context, toolName, id string, args json.RawMessage) {
	r.emitNotify(
		ctx,
		ext.EventToolExecutionStart,
		ext.ToolExecutionStartEvent{ToolName: toolName, ToolCallID: id, Args: args},
	)
}

func (r *Runner) EmitToolExecutionEnd(ctx context.Context, toolName, id string, isError bool) {
	r.emitNotify(
		ctx,
		ext.EventToolExecutionEnd,
		ext.ToolExecutionEndEvent{ToolName: toolName, ToolCallID: id, IsError: isError},
	)
}

// EmitBeforeAgentStart runs before_agent_start; returns prompt rewrite + append text.
func (r *Runner) EmitBeforeAgentStart(ctx context.Context, prompt string) (newPrompt, appendText string) {
	if r == nil {
		return prompt, ""
	}
	ev := ext.BeforeAgentStartEvent{Prompt: prompt}
	out := prompt
	var appends []string
	for _, h := range r.handlers(ext.EventBeforeAgentStart) {
		res := callBeforeAgentStart(h, ev, r.context(ctx))
		if res == nil {
			continue
		}
		if res.Prompt != "" {
			out = res.Prompt
			ev.Prompt = out
		}
		if res.SystemPromptAppend != "" {
			appends = append(appends, res.SystemPromptAppend)
		}
	}
	return out, strings.Join(appends, "\n")
}

// EmitUserInput runs user_input intercepts. handled=true means skip the agent loop.
func (r *Runner) EmitUserInput(ctx context.Context, text string) (out string, handled bool) {
	if r == nil {
		return text, false
	}
	ev := ext.UserInputEvent{Text: text}
	out = text
	for _, h := range r.handlers(ext.EventUserInput) {
		res := callUserInput(h, ev, r.context(ctx))
		if res == nil {
			continue
		}
		if res.Text != "" {
			out = res.Text
			ev.Text = out
		}
		if res.Handled {
			return out, true
		}
	}
	return out, false
}

// EmitSessionCompact notifies listeners that compaction ran.
func (r *Runner) EmitSessionCompact(ctx context.Context, reason string) {
	r.emitNotify(ctx, ext.EventSessionCompact, ext.SessionCompactEvent{Reason: reason})
}

func (r *Runner) emitNotify(ctx context.Context, event string, payload any) {
	if r == nil {
		return
	}
	for _, h := range r.handlers(event) {
		callNotify(h, payload, r.context(ctx))
	}
}

// handlers returns the cached handler list for event. Registration is
// write-once per extension and the cache is dropped on every topology change,
// so this is a map lookup instead of a walk over all fibers.
func (r *Runner) handlers(event string) []any {
	if r == nil {
		return nil
	}
	return r.snapshot().handlers[event]
}

func (r *Runner) context(ctx ...context.Context) *ext.Context {
	r.mu.RLock()
	defer r.mu.RUnlock()
	callCtx := r.ctx
	if len(ctx) > 0 {
		callCtx = ctx[0]
	}
	return &ext.Context{
		Context: callCtx, Cwd: r.cwd, SessionID: r.session, HasUI: r.hasUI, UI: r.ui,
	}
}

func callToolCall(h any, ev ext.ToolCallEvent, ctx *ext.Context) *ext.ToolCallResult {
	switch fn := h.(type) {
	case func(ext.ToolCallEvent, *ext.Context) *ext.ToolCallResult:
		return fn(ev, ctx)
	case func(ext.ToolCallEvent, *ext.Context) (*ext.ToolCallResult, error):
		res, err := fn(ev, ctx)
		if err != nil {
			debuglog.Logf("extension: tool_call: %v", err)
		}
		return res
	default:
		return callViaReflect[ext.ToolCallResult](h, ev, ctx)
	}
}

func callToolResult(h any, ev ext.ToolResultEvent, ctx *ext.Context) *ext.ToolResultResult {
	switch fn := h.(type) {
	case func(ext.ToolResultEvent, *ext.Context) *ext.ToolResultResult:
		return fn(ev, ctx)
	default:
		return callViaReflect[ext.ToolResultResult](h, ev, ctx)
	}
}

func callSessionBeforeSwitch(h any, ev ext.SessionBeforeSwitchEvent, ctx *ext.Context) *ext.SessionBeforeSwitchResult {
	switch fn := h.(type) {
	case func(ext.SessionBeforeSwitchEvent, *ext.Context) *ext.SessionBeforeSwitchResult:
		return fn(ev, ctx)
	default:
		return callViaReflect[ext.SessionBeforeSwitchResult](h, ev, ctx)
	}
}

func callBeforeAgentStart(h any, ev ext.BeforeAgentStartEvent, ctx *ext.Context) *ext.BeforeAgentStartResult {
	switch fn := h.(type) {
	case func(ext.BeforeAgentStartEvent, *ext.Context) *ext.BeforeAgentStartResult:
		return fn(ev, ctx)
	default:
		return callViaReflect[ext.BeforeAgentStartResult](h, ev, ctx)
	}
}

func callUserInput(h any, ev ext.UserInputEvent, ctx *ext.Context) *ext.UserInputResult {
	switch fn := h.(type) {
	case func(ext.UserInputEvent, *ext.Context) *ext.UserInputResult:
		return fn(ev, ctx)
	default:
		return callViaReflect[ext.UserInputResult](h, ev, ctx)
	}
}

func callNotify(h, payload any, ctx *ext.Context) {
	v := reflect.ValueOf(h)
	if v.Kind() != reflect.Func {
		return
	}
	t := v.Type()
	if t.NumIn() < 2 {
		return
	}
	args := []reflect.Value{reflect.ValueOf(payload), reflect.ValueOf(ctx)}
	// Coerce payload type if needed.
	if args[0].Type() != t.In(0) && args[0].Type().ConvertibleTo(t.In(0)) {
		args[0] = args[0].Convert(t.In(0))
	}
	if args[0].Type() != t.In(0) {
		// Build zero of expected and try assign from interface.
		return
	}
	defer func() {
		if rec := recover(); rec != nil {
			debuglog.Logf("extension: handler panic: %v", rec)
		}
	}()
	v.Call(args)
}

func callViaReflect[T any](h, payload any, ctx *ext.Context) *T {
	v := reflect.ValueOf(h)
	if v.Kind() != reflect.Func {
		return nil
	}
	defer func() {
		if rec := recover(); rec != nil {
			debuglog.Logf("extension: handler panic: %v", rec)
		}
	}()
	outs := v.Call([]reflect.Value{reflect.ValueOf(payload), reflect.ValueOf(ctx)})
	if len(outs) == 0 || !outs[0].IsValid() || outs[0].IsNil() {
		return nil
	}
	if res, ok := reflect.TypeAssert[*T](outs[0]); ok {
		return res
	}
	return nil
}
