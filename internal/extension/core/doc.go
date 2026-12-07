// Package core is the extension kernel: per-extension lifecycle and the
// aggregated host view live here, independent of the connection carrier.
//
//   - api.go:     BuildAPI, which turns a transport's registrations into
//     host-side tool/command/event shims.
//   - fiber.go:   Fiber, the state machine around a transport.Transport
//     (pending → loading → active → failed/disposed), including hot swap.
//   - runner.go:  Runner, which aggregates the fibers and dispatches events.
//   - view.go:    the Runner's cached read model (tools, commands, handlers).
//   - manage.go:  the Runner's per-extension topology mutations (load, unload,
//     reload, state queries).
//
// Fiber and Runner only see transport.Transport. A new carrier (HTTP, ...) is
// a transport implementation plus a Factory registered under its manifest name,
// not a kernel change. The default PXB stdio implementation lives under
// internal/extension/transport/stdio and is installed by the bootstrap package.
// The transport half stays dumb: callers pass a HostSink to receive spontaneous
// frames and read registrations back through Tools/Commands. The Runner half
// knows about phi's tools and the SDK types; the loader below it knows nothing
// about any of this.
package core
