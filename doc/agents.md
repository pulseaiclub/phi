# Sub-Agent Specs

Sub-agent roles are markdown files: frontmatter declares what the role may
do, the body is the prompt every task for that role ends with.

## Built-ins

`explore` (default, read-only recon), `review` (diffs and checks, no edits),
and `worker` (full tools, scoped implementation) ship compiled-in under
`internal/agent/agents/`. They always exist; you do not need any file to use
them.

## Custom roles

Drop `*.md` files into:

| Root | Path | Wins over |
|---|---|---|
| Project | `<project>/.phi/agents/*.md` (from cwd up to the git root) | user specs, built-ins |
| User | `~/.phi/agents/*.md` | built-ins |

A spec whose `name` matches an existing role replaces it; a new `name` adds a
role. Only top-level `*.md` files are read.

## Format

```markdown
---
name: planner
description: Plans a change as concrete steps before any edit happens.
tools: [read-only, edit]
---

You are a planner sub-agent. Produce a step-by-step implementation plan.

Notes:
1. Do not modify files beyond what `tools:` allows.
2. Return the plan as numbered steps with file paths.
```

### Frontmatter

| Key | Required | Meaning |
|---|---|---|
| `name` | yes | Role slug (`[a-z][a-z0-9_-]*`, ≤64 chars); this is what `agent_spawn`'s `role` accepts. |
| `description` | no | One-liner shown in `agent_spawn` docs and the system prompt catalog. |
| `tools` | no | Tool selection; see below. Defaults to `read-only`. |

Unknown frontmatter keys are ignored. A spec that fails to parse (missing
`---` block, missing `name`, empty body) is skipped — one bad file cannot
hide the rest.

### Tools

Tokens are applied in order; later tokens add to earlier ones:

- `read-only` — `bash`, `read`, `grep`, `find`, `ls` (no write/edit).
- `default` — everything above plus `edit` and `write`.
- A tool name — adds that one tool, e.g. `[read-only, edit]` reads everywhere
  and edits but never writes.

Unknown names are logged and ignored. An empty or missing `tools:` means
`read-only`, so a typo degrades to no write access instead of too much.

## Runtime behavior

- Custom roles inherit the parent session's model; the three built-ins also
  accept per-role model overrides (`agents.models` in config.yaml).
- Child roles resolve at spawn time, so specs added mid-session apply to the
  next sub-agent immediately; the parent's `agent_spawn` role list and system
  prompt refresh when the session's engine is rebuilt (e.g. toggling
  sub-agents or switching sessions).
- Children never get `agent_*` tools: a sub-agent cannot spawn further
  sub-agents, regardless of its spec.
