# Plugin API

Phi runs Lua 5.4 plugins in-process. The current API version is `1`. Plugins can register tools, HTTP model providers, or models that generate their own response streams.

> Plugins are not sandboxed. Load only trusted code, and keep API keys out of source files.

## Create a plugin

From the project root:

```sh
mkdir -p .phi/plugins/my-plugin
cd .phi/plugins/my-plugin
phi plugin init
```

The command uses the current directory name as the plugin ID and creates `src/my-plugin/init.lua` without overwriting an existing file. Names must start with an ASCII letter or digit and contain only ASCII letters, digits, `-`, or `_`.

Complete entry point:

```lua
local M = { id = "my-plugin", api = 1, version = "0.1.0" }

function M.setup(phi)
  phi.tool {
    name = "my-plugin_echo",
    description = "Echo the input text",
    readable = true,
    input = {
      text = phi.schema.string("Text to echo"),
    },
    run = function(input)
      return input.text
    end,
  }
end

return M
```

The entry point returns a module table: `id` must match the plugin directory name, and `api` must be the number `1`. `version` is an optional string; `setup` is an optional function.

`phi` is the argument to `setup`, not a global. Put the registration examples below inside `setup`, and use dot calls.

By default, Phi searches `.phi/plugins` in the current directory and its ancestors, stopping at the nearest repository root (or the filesystem root outside a repository), plus `~/.phi/plugins`. Each plugin entry is `<plugins-root>/<id>/src/<id>/init.lua`.

A non-empty list in `~/.phi/config.yaml` replaces the default search paths:

```yaml
plugins:
  - ~/.phi/plugins
  - /absolute/path/to/plugins
```

Restart Phi after changing a plugin. Startup still requires a working model configuration.

## Tools: `phi.tool`

| Field | Required | Contract |
| --- | --- | --- |
| `name` | Yes | Non-empty string matching `[A-Za-z0-9_.-]+`; a plugin prefix is recommended |
| `description` | Yes | String describing the tool to the model |
| `input` | Yes | Table of schema fields, or an explicit `phi.schema.object(...)`; the top level must be a non-optional object |
| `readable` | No | Boolean, default `false`; declares the tool read-only and free of side effects, allowing parallel execution |
| `run` | Yes | `function(input)`, receiving a validated Lua table |

Tool names must not conflict with built-ins or other plugins. Declarations reject fields not listed above.

`run` must return exactly one value: a string, or a table containing only a string `content` field:

```lua
return "result text"
-- Or:
return { content = "result text" }
```

Use `error("specific failure reason")` to report failure. Invalid input is rejected before `run` executes.

Plugin tools are available to the main agent; sub-agents do not inherit them automatically. Lua callbacks within one plugin always run serially, even with `readable = true`.

## Input schemas: `phi.schema`

A `?` marks an optional argument:

```text
phi.schema.string(description?, options?)
phi.schema.integer(description?, options?)
phi.schema.number(description?, options?)
phi.schema.boolean(description?, options?)
phi.schema.enum(values, description?, options?)
phi.schema.array(itemSchema, description?, options?)
phi.schema.object(fields, description?, options?)
```

`description` is a string. `options` accepts only `{ optional = boolean }`; fields are required by default. Use `nil` as a placeholder when omitting the description:

```lua
input = {
  query = phi.schema.string("Search query"),
  mode = phi.schema.enum({ "exact", "prefix" }),
  tags = phi.schema.array(phi.schema.string(), nil, { optional = true }),
  page = phi.schema.object {
    limit = phi.schema.integer("Page size"),
    offset = phi.schema.integer(nil, { optional = true }),
  },
}
```

- `enum` takes a non-empty array of strings, numbers, or booleans.
- JSON objects become Lua tables; arrays use 1-based indexing. Types are not implicitly converted.
- `optional` permits a missing field, not JSON `null`.
- Undeclared input fields pass through to Lua unchanged, except JSON `null`
  becomes `nil` — indistinguishable from a missing field — and nulls in
  undeclared arrays leave holes in the 1-based indexing.
- Handle defaults and business validation in `run`. `input` is not raw JSON Schema.

## HTTP model providers: `phi.model`

For services compatible with Phi's built-in HTTP protocols, register connection settings:

```lua
phi.model {
  id = "local",
  api = "OpenAI",
  base_url = "http://localhost:11434/v1",
  models = {
    {
      id = "example:latest",
      context_window = 32768,
      max_tokens = 4096,
      image_enabled = false,
    },
  },
}
```

Providers accept only `id`, `api`, `base_url`, and `models`, all required:

- `id` must match `[A-Za-z0-9][A-Za-z0-9_.-]*`.
- `api` is one of `OpenAI`, `OpenAIResponses`, `Anthropic`, or `Gemini`, case-sensitive.
- `base_url` must be an absolute HTTP(S) URL without credentials or a fragment.
- `models` is a contiguous, 1-based array.

Each model accepts only these fields:

| Field | Required | Contract |
| --- | --- | --- |
| `id` | Yes | Non-empty string without `/`, spaces, tabs, carriage returns, or newlines; `:` is allowed |
| `context_window` | Yes | Positive integer |
| `max_tokens` | Yes | Positive integer, no greater than `context_window` |
| `image_enabled` | No | Boolean, default `false` |

The resulting model name is `<provider>/<model>`, such as `local/example:latest`. For API keys, configure a model with the same name under `models` in `~/.phi/config.yaml`. User configuration takes precedence over plugin defaults. See [models.md](models.md).

## Lua streaming models: `phi.chat`

To generate a response stream in the plugin, register a `stream` callback:

```lua
phi.chat {
  id = "my-plugin-chat",
  context_window = 32768,
  max_tokens = 4096,
  stream = function(request, emit)
    local last = request.messages[#request.messages]
    emit { content = "Echo: " .. (last and last.content or "") }
  end,
}
```

Only `id`, `context_window`, `max_tokens`, `image_enabled`, and `stream` are accepted. The first four follow the model field constraints above; `image_enabled` is optional. `stream` must be a function. `id` is the complete model name, without an automatic provider or plugin prefix.

### `request`

| Field | Structure |
| --- | --- |
| `system_prompt` | String |
| `messages` | Array of messages with `role` and `content`, plus the optional fields below when applicable |
| `messages[i].tool_call_id` | Call ID associated with a tool result |
| `messages[i].tool_calls` | Array of objects with `id`, `name`, and `arguments`; `arguments` is a JSON string |
| `messages[i].images` | Array of objects with `data` and `mime_type`; `data` is a base64-encoded image string and `mime_type` is its MIME type |
| `tools` | Array of objects with `name`, `description`, and `parameters`; `parameters` is a Lua table containing the parameter schema |

All arrays use 1-based indexing.

### `emit(event)`

Pass one table per call, containing exactly one of these fields:

| Field | Value and behavior |
| --- | --- |
| `content` | Non-empty string; appends a text delta |
| `reasoning` | Non-empty string; appends a reasoning delta |
| `usage` | `{ prompt_tokens = 0, completion_tokens = 0, total_tokens = 0 }`; all three must be non-negative integers; later emissions replace earlier ones |
| `tool_calls` | Array of complete tool calls; multiple emissions are appended |

Tool call example:

```lua
emit {
  tool_calls = {
    { id = "call_1", name = "my-plugin_echo", arguments = '{"text":"hello"}' },
  },
}
```

Each call accepts only non-empty strings `id` and `name`, plus `arguments` containing valid JSON text. Emit complete calls, not argument fragments.

Emit text deltas, not the accumulated response. `usage` and `tool_calls` are committed in the final result; emitting tool calls does not immediately stop the function.

When `stream` returns normally, the host generates the completion event and ignores the return value. Uncaught Lua errors or `emit` validation errors fail the turn.

Context compaction uses the same `stream`: `messages` contains a single user summarization request, and the host uses the accumulated `content` as the summary.

## Load errors

A failed `setup` rolls back all declarations from that plugin for the current load. Name conflicts cause registration failures. Do not rely on load order to override another plugin, and avoid tool or model names that differ only in case.

For load failures, check the entry path, `id`, `api`, unknown declaration fields, and name conflicts first.
