# Plugins

In-process Lua 5.4 plugin runtime built on [lug](https://github.com/pulseaiclub/lug). Each plugin is a
source tree with an `init.lua` entry that returns a module table (`id`, `api`, `version`) and an optional
`setup(plugin)` registering tools via `plugin.tool` / `plugin.schema`, endpoint model providers via
`plugin.model`, and plugin-served streaming chat models via `plugin.chat`. Tools surface as regular
`tooldef.Tool` values; Lua callbacks run inside the host process, serialized per runtime, with contexts
propagated from the caller.

## Install or remove a plugin

```sh
phi plugin install https://github.com/acme/my-plugin@v1.2.0
phi plugin install ./my-plugin
phi plugin list
phi plugin remove my-plugin
```

Use `@<tag>` or `@<full-commit>` to select an exact Git version. Without a version, Phi installs the
repository's default branch at its current commit. Remote installs require `git` and a public HTTPS URL
(or `github:owner/repo`); local installs copy the directory without modifying the original.
Each source must have one `src/<id>/init.lua` entry.

Phi installs a managed copy under `~/.phi/plugins/<id>` and refuses to overwrite an existing directory.
If custom `plugins` paths exclude that root, include `~/.phi/plugins` in your configuration before installing.
`remove` takes the plugin ID and removes only the managed user copy, not manually created plugins or
project copies. Restart Phi after installing or removing a plugin.

Installation does not run Lua or automatically install `.rockspec` dependencies. Plugin code can still
use lug's `pkg.add` for compatible pure-Lua dependencies. Plugins are not sandboxed: install only sources
and dependencies you trust.

## Create a plugin

With the default plugin paths, Phi discovers project plugins under `.phi/plugins` on startup:

```sh
mkdir -p .phi/plugins/my-plugin
cd .phi/plugins/my-plugin
phi plugin init
```

`phi plugin init` uses the current directory name as the plugin ID. Start the name with an
ASCII letter or digit and use only ASCII letters, digits, `-`, and `_`. The command creates
`src/<id>/init.lua` with a working echo tool and never overwrites an existing entry.
To share a plugin across projects, put its directory under `~/.phi/plugins` instead.
If you configured custom `plugins` paths, put the plugin directory under one of those roots.
`phi plugin init` does not change your configuration.

## List plugins

Run `phi plugin list` to see plugin directory names and paths for the current project.
It scans the default project and user roots, or the roots configured under `plugins` in
`~/.phi/config.yaml`. Managed copies show their installation source and, for Git, the resolved commit.
The list is based on `src/<id>/init.lua` entries: it does not run Lua or check whether a plugin can load,
and it does not require a configured model.

## SDK

Every package's `package.path` includes `<manager root>/sdk/src` (appended
last), so a plugin can `local sdk = require("plugin")` for typed builders
(`sdk.tool`, `sdk.model`, `sdk.chat`) when that library is present under the
plugins root. A package shipping its own `plugin` module overrides the shared
one because the SDK path is appended last. Types are annotations for editors
(LuaLS resolves the require); lug's in-process checker checks each file
independently, so plugins that want in-file type checking keep local contracts.

## Chat models

`plugin.chat` registers a model served by the plugin itself: a Lua
`stream(request, emit)` function produces the event stream instead of an HTTP
endpoint. The host wraps it as an ordinary `llm.ChatClient`, so the agent loop,
TUI transcript, tool rounds, and compaction treat it exactly like any other
model — the produced stream joins the real stream, no side channel.

```lua
phi.chat{
  id = "my-model",
  context_window = 128000,
  max_tokens = 8192,
  stream = function(request, emit)
    emit{content = "hello: " .. request.messages[#request.messages].content}
    emit{usage = {prompt_tokens = 1, completion_tokens = 1, total_tokens = 2}}
  end,
}
```

`request` carries `system_prompt`, `messages` (role, content, tool_call_id,
tool_calls, images) and `tools` (name, description, parameters). Each `emit`
call carries exactly one field:

| Field | Shape | Effect |
| ----- | ----- | ------ |
| `content` | non-empty string | assistant text delta (deltas only, the host accumulates) |
| `reasoning` | non-empty string | reasoning delta |
| `usage` | `{prompt_tokens, completion_tokens, total_tokens}` | non-negative integers, reported on the final event |
| `tool_calls` | `{{id, name, arguments}}` | complete calls (arguments is a JSON string); the host stops the turn with `tool_use` |

The host appends the terminal `done` event after `stream` returns; `error(...)`
or a bad `emit` fails the turn. `Compact` reuses the same function: the
summarization prompt arrives as a single user message.

## App wiring

At startup the loader (`cmd/bootstrap.go` / `cmd/tui.go`) discovers packages in
every configured plugin root — `~/.phi/plugins` by default, overridable with the
`plugins` key in `~/.phi/config.yaml` — and registers what they declare:
endpoint provider models (`ModelProvider.Configs()` → `core.ModelConfig`, named
`<provider>/<model>`) and chat models (named by their `id`) into
`internal/project/model`'s registry, chat client bindings alongside them, and
tools into `internal/tools`' extra registry so every parent engine runs them
(sub-agent role tools stay verbatim). From there they are ordinary: models are
selectable in the picker, resolvable by `FindModel`, and streaming through the
standard path (SSE client or the plugin's stream function — no plugin-specific
transport); config `models[]` entries with the same name win, which is how a
hosted provider gets an `api_key`. Tool names may not shadow built-ins.

## Guarantees

- **Atomic registration**: a package whose `setup` fails contributes nothing; duplicate tool names or
  provider ids discard every conflicting plugin, and diagnostics explain why.
- **Serialized calls**: `callbackMu` serializes Lua invocations per runtime; the caller's context is set
  for the duration of the callback and restored afterwards.
- **Full Lua access**: plugins receive lug's complete standard library, including filesystem, networking,
  package management, coroutines, cryptography, and debugging APIs. Plugin callbacks run in the host process;
  do not install untrusted plugins.
- **Load-safe**: a load with a new package list closes the previous generation of runtimes first.
- **Typed Lua**: plugins may use lug's optional type annotations (`type X = {...}`, typed parameters);
  the typed compiler runs at load time, so type errors fail the plugin with a setup diagnostic.
