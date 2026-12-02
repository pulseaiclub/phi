// Package core is the extension kernel, mirroring cordis's core package: the
// transport, the per-extension lifecycle and the aggregation live here as
// files of one package.
//
//   - transport.go: the Transport interface — one live connection to an
//     extension, whatever carries the frames — plus the factories that pick a
//     carrier per manifest (TransportSet) and BuildAPI, which turns a
//     transport's registrations into host-side tool/command/event shims.
//   - proc.go:    Proc, the default Transport: PXB frames over a subprocess's
//     stdin/stdout, the handshake (Hello → HelloAck → Register*/Subscribe →
//     Ready), request/response RPC with per-tool timeouts, and teardown
//     (graceful Shutdown, then kill).
//   - fiber.go:   Fiber, the state machine around a Transport (pending →
//     loading → active → failed/disposed), including hot swap.
//   - runner.go:  Runner, which aggregates the fibers and dispatches events.
//   - view.go:    the Runner's cached read model (tools, commands, handlers).
//   - manage.go:  the Runner's per-extension topology mutations (load, unload,
//     reload, state queries).
//
// Fiber and Runner only ever see Transport; nothing in the kernel names Proc.
// A new carrier (HTTP, ...) is therefore a Transport implementation plus a
// TransportFactory registered under its manifest name, not a kernel change.
// The transport half stays dumb: callers pass a HostSink to receive
// spontaneous frames and read registrations back through Tools/Commands. The
// Runner half knows about phi's tools and the SDK types; the loader below it
// knows nothing about any of this.
package core
