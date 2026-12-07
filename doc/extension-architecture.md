# Extension Architecture

How phi loads, runs and hot-swaps PXB extensions. For the user-facing side see
[extension-management-guide.md](extension-management-guide.md); for the wire
protocol see [extensions.md](extensions.md).

The design follows [Cordis](https://github.com/cordiverse/cordis): every
extension is a supervised unit with its own lifecycle, and the loader is
separate from the runtime.

## Layers

```
Runner     one per phi process: owns the fiber set, dispatches host events
  ↓
Fiber      one per extension: lifecycle, transport handle, last error
  ↓
Transport  one live connection (transport.Transport interface)
  ↓
stdio.Transport PXB over a subprocess's stdio — the default Transport
```

`internal/extension` also holds `loader` (discovery + `phi.yaml`), `create`
(materialising an extension module for tests and `phi ext create`), `install`
(fetching extensions), `core` (lifecycle and aggregation) and `transport`
(carrier contracts plus the `stdio` PXB implementation). Neither the Runner nor
the Fiber names `*stdio.Transport`: the carrier is selected per manifest
(`transport:`, empty = `pxb`) through a `transport.Set`, so another carrier —
HTTP, say — is one more implementation plus a factory and no kernel change. The
bootstrap installs the default stdio factory. The Runner never touches PXB
directly; the Fiber never touches the TUI.

## Fiber states

```
Load()                     Reload() → new process, old one closed after handshake
  pending ──→ loading ──→ active
                            │  │
             (start error) ─┘  └──── Unload() ──→ disposed
```

- **pending** — no transport: never started.
- **loading** — a blocking start is in flight.
- **active** — running and handshaken.
- **failed** — start failed, or the transport closed on its own. `Fiber.State()`
  reports `failed` whenever an "active" fiber's transport is already closed, so
  the host cannot advertise an extension it can no longer call.
- **disposed** — permanently shut down; cannot be loaded again.

## Operations

| Operation | Effect | Guarantee |
| --- | --- | --- |
| `Load` | start the transport, handshake, publish | a name is reserved before the slow start, so two concurrent loads cannot both win |
| `Unload` | close the transport, `disposed` | idempotent; releases tools, commands and handlers |
| `Reload` | start a replacement, then close the old transport | the replacement handshakes **before** the old transport is closed: a broken build leaves the running extension serving, reporting the error but staying `active` |

`Runner.LoadExtension/UnloadExtension/ReloadExtension` are the entry points the
TUI uses. They own the map entry and the host wiring; `Fiber` only owns the
transport.

## Concurrency

Two locks per fiber, deliberately:

- `opMu` serialises lifecycle operations. Starting and stopping block on the
  child (handshake, shutdown budget), so a reload's check-then-act window has to
  stay atomic across that I/O. Without it a reload racing an unload can publish
  a live process onto a disposed fiber — a child nothing owns and nothing will
  ever close.
- `mu` guards the published fields (`state`, `transport`, `api`, `err`) and is
  the only lock read paths take.

`Runner.mu` guards the fiber map and a cached read model. Mutating operations
hold it only to edit the map; they do subprocess I/O outside it, so a slow
extension never blocks dispatch.

## The read model

Event dispatch used to walk every fiber and re-allocate handler lists four times
per tool call. Instead, `Runner` keeps an immutable snapshot (`view.go`) of
everything the host derives from extensions — event handlers, the tool list,
extension tools, slash commands — and rebuilds it only when the topology
changes. Hot paths become one map lookup, and the per-tool-call cost is flat in
the number of extensions.

Two properties fall out of the snapshot:

- **Deterministic order.** Fibers live in a map, so iterating them is
  randomised. The model sorts by extension name, which makes "first handler
  wins" (tool-call blocking, prompt rewriting, user-input interception)
  reproducible.
- **Cheap staleness.** Handler, tool and command registration is write-once: the
  SDK serialises it during the handshake and `stdio.Transport` drops register frames
  afterwards, and a hot swap replaces the whole API. So the only thing that can
  invalidate the model is a topology change, and every mutation path calls
  `invalidateLocked`.

Invalidation is not enough on its own — the host also has to refresh its own
copy of the tool schemas and the palette. Every mutation calls
`topologyChanged()`, which drops the model and fires the `SetOnChange` hook.
The TUI wires that hook to `ExtTopologyChangedMsg`, which refreshes the agent's
tool list and re-syncs the slash commands, so a reload (which runs off the
UI goroutine) cannot leave the palette showing commands that no longer exist.

## Packages

| Package | Contents |
| --- | --- |
| `core` | the kernel: `api.go` (`BuildAPI`), `fiber.go` (the `Fiber` state machine), `runner.go` (event dispatch, host binding, `Close`), `view.go` (cached read model), `manage.go` (per-extension load/unload/reload) |
| `transport` | `Transport` and `HostSink` contracts, `Factory`, carrier selection via `Set` |
| `transport/stdio` | `Transport`: PXB framing, handshake, RPC and teardown over a subprocess's stdio |
| `ui` | composable host UI: `Funcs`, `Interceptor` / `Chain`, `Multi`, ready-made layers |

`Load` (the `extension` package's `load.go`) is the bootstrap: discovery plus the
first start of every extension.

## Host UI

Extension UI effects (toast, confirm, footer status) cross the kernel as `ext.UI`
calls and land in `ui`, which is a toolkit rather than one implementation: a host
composes the behaviour it wants instead of branching on mode.

- `Funcs` turns functions into an `ext.UI`; a nil function drops the effect
  (refuses, for confirm), so a host wires only what it can show.
- `Interceptor` is one layer with per-effect hooks shaped `func(args…, next)`:
  rewrite and call `next`, short-circuit with your own result, or return to drop.
  `Chain(sink, layers…)` folds them; `layers[0]` is outermost and sees every
  effect first.
- `Multi(sinks…)` fans out: toasts and status reach every sink, a confirm stops
  at the first approval. Policy that must be able to *refuse* belongs in an
  `Interceptor`, not in `Multi`.
- Ready-made layers: `MinLevel`, `AutoConfirm(PolicyAsk | PolicyDeny | PolicyAllow)`,
  `Log(w)`. `Kind` / `ParseKind` normalise the wire level string in one place.

`ext.NopUI` is the drop-everything, deny-by-default leaf. `NewRunnerWithHost`
substitutes it for a nil `HostOpts.UI`, so the kernel and every `ext.Context`
see a non-nil UI. The TUI wires `Funcs` onto its bus; `phi run` wires
`Chain(ext.NopUI{}, ui.Log(os.Stderr))`, so headless toasts reach stderr
instead of vanishing.
