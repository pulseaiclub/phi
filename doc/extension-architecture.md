# Extension Architecture

Phi supports model-only Lua extensions. For authoring and installation, see
[extensions.md](extensions.md) and
[extension-management-guide.md](extension-management-guide.md).

## Loading

```
loader.Discover        user/project phi.yaml manifests, project wins by name
  ↓
lua.Start              compile the .lua entry → fresh lug environment → run
  ↓
core.Runner            model routes and per-extension lifecycle
  ↓
agent.Runtime          extension-served model or a built-in provider client
```

A failed extension becomes a warning and does not block other extensions. The
initial load is silent; explicit load/unload/reload operations notify the TUI.

## Runtime confinement

Each extension owns one `lug.Env` and serializes every call into it with a run
token; separate extensions run independently. Scripts are synchronous: a call
takes the token until the Lua function returns, and one environment never runs
two calls at once.

`stream(request, emit)` receives parsed message/tool JSON as Lua tables and
emits delta tables. The host consumes deltas through the normal
`internal/llm/extmodel` accumulator and appends the terminal `done` event.

`phi.sse` runs HTTP in Go, checks status and content type, parses SSE fields,
and invokes the Lua `on_event` callback inline for each event. Context
cancellation aborts the HTTP request and makes emit fail; a handler blocked in
a pure Lua loop cannot be preempted, and `Runtime.Close` does not wait for it.

## Lifecycle

- **Load:** compile and run the entry before publishing the runtime.
- **Reload:** build a fresh replacement first. Close the old runtime only after
  successful initialization. A failed replacement leaves the old one active.
- **Unload/Close:** cancel active HTTP requests and emits. The runtime stops
  accepting streams; an in-flight Lua call returns at its next bridge call.
- Lifecycle operations are serialized per runner so reload/unload races cannot
  publish a replacement after disposal.

Model routes are sorted by extension name. The first registration of a model
name wins. Extension models shadow configured models with the same name.

## Packages

| Package | Responsibility |
| --- | --- |
| `internal/extension/api` | Neutral model registration and stream DTOs |
| `internal/extension/loader` | `phi.yaml` parsing and user/project discovery |
| `internal/extension/lua` | lug environment, bridge bindings, model streams, SSE |
| `internal/extension/core` | Runtime ownership, model routes, reload/unload |
| `internal/extension/install` | Managed GitHub source install/update/remove |
| `internal/llm/extmodel` | Delta accumulation and `llm.ChatClient` adapter |

There is no subprocess transport, RPC handshake, extension UI bridge, tool
registry, command registry, or lifecycle event dispatcher.
