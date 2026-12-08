# Context ownership

Contexts define who owns work and who can stop it. A context passed to an
operation must remain the parent of its subprocesses, network requests,
background goroutines, and extension calls; lower layers must not replace it
with `context.Background()`.

## Ownership

- **Application root:** interactive entry points create a signal-aware root.
  The application and TUI receive that context and stop when it is canceled.
  Shutdown cleanup may use its own bounded context when it must run after the
  root has been canceled.
- **Controller and components:** long-lived owners receive a lifecycle context
  at construction. Each prompt, session transition, search, or other operation
  derives a child context and cancels it when superseded or finished.
- **External operations:** Git, diff, MCP, extension, and SDK calls receive the
  context of the operation that started them. A subprocess or request must not
  outlive its owner.
- **Jobs:** the manager owns each job's lifetime. `Spawn`'s context controls
  whether the caller can start a job; `Wait`'s context controls only how long
  that caller waits. A timed-out wait does not cancel the job. Manager shutdown
  cancels jobs it still owns.
- **Extensions:** host operation contexts flow through transports. SDK
  `RunContext` supplies the extension lifecycle context to handlers and model
  streams. Per-tool cancellation is limited to what the active transport
  protocol can represent; lifecycle cancellation still stops all handlers.

## Detached work and roots

Every goroutine must have an owner and a cancellation path. Prefer deriving
work from the owner's context, and cancel operation contexts on completion or
replacement. `context.Background()` belongs at signal-aware application roots,
in compatibility wrappers for context-free APIs that create a standalone
owner, or for explicitly independent work. If cleanup must continue after
owner cancellation, give it a bounded cleanup context and keep that exception
local to shutdown.

Compatibility constructors such as `NewController` and `NewPool` create
standalone roots for existing callers. Application code should use their
context-aware counterparts so work is attached to the application or
component lifecycle.
