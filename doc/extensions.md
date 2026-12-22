# Lua model extensions

Phi loads Lua extensions in-process. `lug` interprets each entry file directly,
so there is no Node.js installation, build step, native extension binary,
subprocess, or wire protocol.

The current extension API is deliberately small: register models, serve model
streams, and consume upstream Server-Sent Events (SSE). Extension tools, slash
commands, lifecycle interceptors, and extension UI are not supported.

> **Security:** Extensions run inside the Phi process and can make network
> requests through `phi.sse`. Only install sources you trust. lug is not a
> security sandbox.

## Layout

| Location | Scope |
|----------|-------|
| `~/.phi/extensions/<name>/phi.yaml` | Global |
| `<cwd>/.phi/extensions/<name>/phi.yaml` | Project-local |

Project extensions replace global extensions with the same name. Disable all
extensions with `PHI_EXTENSIONS=off`.

```yaml
name: proxy
version: "0.1.0"
entry: index.lua
description: OpenAI-compatible SSE proxy
enabled: true
```

`entry` must be a `.lua` file inside the extension directory. The entry runs
once at load time and calls `phi.register_model` for every model it provides.
A compile or runtime error while loading fails the extension: Phi shows a
warning toast and lists it as `failed` with the error message in
`Ctrl+K → extensions → list`.

```lua
phi.register_model{
  name = "echo",
  context_window = 128000,
  image_enabled = true,
  think_enabled = true,
  think_level = "high",
  stream = function(request, emit)
    local last = request.messages[#request.messages].content or ""
    emit{content = "echo: " .. last}
    emit{usage = {prompt_tokens = 1, completion_tokens = 1, total_tokens = 2}}
  end,
}
```

The host adds the terminal `done` event after `stream` returns. Calling
`error(...)` fails the stream. Emit deltas only, not accumulated text.

`stream` receives two arguments:

| Argument | Shape |
|----------|-------|
| `request` | `{model, system_prompt, think, messages, tools}`; `messages` and `tools` are decoded from JSON (arrays are 1-based Lua tables) |
| `emit` | `emit(delta)` streams one delta; `{content, reasoning, tool_calls, usage}` |

Delta tables are converted back to JSON at the host boundary. Arrays are 1-based
consecutive Lua tables; one empty table encodes as `{}` and a table mixing array
items with string keys is rejected. Lua numbers are `float64`, so JSON integers
travel through Lua as floats.

## Direct-connect models

A registration without `stream` uses Phi's built-in provider clients. `base_url`
is required when the model is selected.

```lua
phi.register_model{
  name = "gateway",
  api = "Anthropic",
  base_url = "https://gateway.example.com",
  api_key = "token",
  context_window = 200000,
}
```

Extension models shadow configured models with the same name. The first
extension in name order wins when two extensions register the same model.

## SSE proxy

`phi.sse(options, on_event)` performs a blocking HTTP request in Go and parses
the SSE stream. It defaults to `POST`, serializes `options.body` as JSON, sets
`Accept: text/event-stream`, and returns at EOF. It raises a Lua error on
transport errors, non-2xx responses, invalid content types, or a callback
error.

```lua
phi.register_model{
  name = "upstream",
  conn = "ext",
  context_window = 200000,
  stream = function(request, emit)
    phi.sse({
      url = "https://api.example.com/v1/chat/completions",
      headers = {Authorization = "Bearer token"},
      body = {
        model = "provider-model",
        stream = true,
        messages = request.messages,
        tools = request.tools,
      },
    }, function(event)
      if event.data == "[DONE]" then return end
      local chunk = phi.json_decode(event.data)
      local choice = chunk.choices and chunk.choices[1]
      local delta = choice and choice.delta
      if delta then
        if delta.content then emit{content = delta.content} end
        if delta.reasoning_content then emit{reasoning = delta.reasoning_content} end
        if delta.tool_calls then emit{tool_calls = delta.tool_calls} end
      end
      if chunk.usage then emit{usage = chunk.usage} end
    end)
  end,
}
```

### Host API

| Binding | Contract |
|---------|----------|
| `phi.register_model(definition)` | Registers a model; see fields above plus `conn` (`""` direct, `"ext"` stream-served) |
| `phi.sse(options, on_event)` | `options`: `url` (required), `method`, `headers` table of strings, `body` JSON-encoded Lua value; `on_event` receives `{event, data, id}` |
| `phi.json_decode(text)` | Parses one JSON value into Lua values, or raises a Lua error |

SSE events support `event`, multi-line `data`, and `id`. Comments and `retry`
are ignored. An event is dispatched on a blank line and once at EOF when data
is pending. Individual SSE fields are limited to 16 MiB.

A complete plugin lives at `.phi/extensions/openai-proxy/`. It registers
`openai-proxy` and translates Phi requests to an OpenAI-compatible
`/chat/completions` endpoint: system prompt, images as `image_url` parts, tool
definitions, tool-call fragments, `reasoning_content`, and usage. Configure it
with `PHI_OPENAI_MODEL` (required upstream model id), `PHI_OPENAI_BASE_URL`, and
`PHI_OPENAI_API_KEY`. A missing `PHI_OPENAI_MODEL` fails the load, so the
extension is listed as `failed` with that message and the model is not
registered. Set `PHI_OPENAI_MOCK=1` to skip the network and stream a canned
echo reply, which is enough to try the plugin in the TUI:

```bash
export PHI_OPENAI_MODEL=gpt-4o-mini PHI_OPENAI_API_KEY=sk-...
```

Other `.phi/` state stays gitignored; this plugin is tracked so the TUI can pick
it up in a fresh checkout.

Cancellation propagates through `phi.sse` and `emit`: cancelling the turn aborts
the HTTP request, and the next `emit` raises an error. A handler blocked in a
pure Lua loop cannot be interrupted, so keep loops bounded. One extension runs
one stream at a time; different extensions stream in parallel.

lug's standard library includes `dofile` and `loadfile`, but they resolve paths
against the Phi process working directory, not the extension directory. Keep an
extension in its entry file.

## Install and reload

```bash
phi plugin install alice/proxy
phi plugin list
phi plugin update proxy
phi plugin remove proxy
```

Git clones can contain Lua source directly. Release archives are named
`{repo}_{version}.tar.gz` and contain `phi.yaml` plus the entry source. SHA-256
checksums are verified when `checksums_{version}.txt` is published.

Use **Ctrl+K → extensions → reload** after editing an installed extension. A
failed reload leaves the previous runtime active.

## Breaking migration from PXB

Native PXB subprocesses and the Go, Rust, and Node PXB SDKs were removed. Old
`exec` / `args` / `transport` manifests do not load. Replace the binary with a
Lua `entry` that registers models at load time. Tools, commands, events, and
extension UI have no compatibility shim.
