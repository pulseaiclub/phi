package ui

import (
	"slices"

	ext "github.com/pulseaiclub/phi/ext/go"
)

// Interceptor is one layer between extensions and a sink UI. Each hook sees its
// effect first and decides what happens to it: rewrite the arguments and call
// next, short-circuit with its own result, or return without calling next to
// drop the effect. A nil hook is transparent, so a layer only spells out the
// effects it cares about. Build chains with Chain.
type Interceptor struct {
	Notify   func(message, kind string, next func(message, kind string))
	Confirm  func(req ext.ConfirmRequest, next func(ext.ConfirmRequest) ext.ConfirmReply) ext.ConfirmReply
	Status   func(key, text string, next func(key, text string))
	Select   func(req ext.SelectRequest, next func(ext.SelectRequest) ext.SelectReply) ext.SelectReply
	Input    func(req ext.InputRequest, next func(ext.InputRequest) ext.InputReply) ext.InputReply
	Progress func(req ext.ProgressRequest, next func(ext.ProgressRequest))
}

// Chain layers interceptors around sink. interceptors[0] is outermost: it sees
// every effect first, and the last interceptor is the one talking to sink.
// A nil sink behaves as ext.NopUI, so a chain never dereferences a nil UI.
func Chain(sink ext.UI, interceptors ...Interceptor) ext.UI {
	if sink == nil {
		sink = ext.NopUI{}
	}
	for _, layer := range slices.Backward(interceptors) {
		sink = layer.around(sink)
	}
	return sink
}

// Multi fans every effect out to each sink in order. Notify and SetStatus reach
// every sink; a confirm stops at the first sink that approves, so observers
// built from Funcs with no ConfirmFn never decide one. Use an Interceptor when a
// layer must be able to refuse a confirm outright.
func Multi(sinks ...ext.UI) ext.UI {
	live := make([]ext.UI, 0, len(sinks))
	for _, s := range sinks {
		if s != nil {
			live = append(live, s)
		}
	}
	return Funcs{
		NotifyFn: func(message, kind string) {
			for _, s := range live {
				s.Notify(message, kind)
			}
		},
		ConfirmFn: func(req ext.ConfirmRequest) ext.ConfirmReply {
			for _, s := range live {
				if reply := s.ConfirmOpts(req); reply.OK {
					return reply
				}
			}
			return ext.ConfirmReply{}
		},
		SetStatusFn: func(key, text string) {
			for _, s := range live {
				s.SetStatus(key, text)
			}
		},
		SelectFn: func(req ext.SelectRequest) ext.SelectReply {
			for _, s := range live {
				if reply := s.Select(req); reply.OK {
					return reply
				}
			}
			return ext.SelectReply{}
		},
		InputFn: func(req ext.InputRequest) ext.InputReply {
			for _, s := range live {
				if reply := s.Input(req); reply.OK {
					return reply
				}
			}
			return ext.InputReply{}
		},
		ProgressFn: func(req ext.ProgressRequest) {
			for _, s := range live {
				s.Progress(req)
			}
		},
	}
}

// around returns the Funcs view of one interceptor sitting in front of next.
// Effects without a hook bind straight to next so they stay transparent.
func (i Interceptor) around(next ext.UI) Funcs {
	f := Funcs{
		NotifyFn: next.Notify, ConfirmFn: next.ConfirmOpts, SetStatusFn: next.SetStatus,
		SelectFn: next.Select, InputFn: next.Input, ProgressFn: next.Progress,
	}
	if i.Notify != nil {
		f.NotifyFn = func(message, kind string) { i.Notify(message, kind, next.Notify) }
	}
	if i.Confirm != nil {
		f.ConfirmFn = func(req ext.ConfirmRequest) ext.ConfirmReply { return i.Confirm(req, next.ConfirmOpts) }
	}
	if i.Status != nil {
		f.SetStatusFn = func(key, text string) { i.Status(key, text, next.SetStatus) }
	}
	if i.Select != nil {
		f.SelectFn = func(req ext.SelectRequest) ext.SelectReply { return i.Select(req, next.Select) }
	}
	if i.Input != nil {
		f.InputFn = func(req ext.InputRequest) ext.InputReply { return i.Input(req, next.Input) }
	}
	if i.Progress != nil {
		f.ProgressFn = func(req ext.ProgressRequest) { i.Progress(req, next.Progress) }
	}
	return f
}
