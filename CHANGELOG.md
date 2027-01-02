# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

This project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **Plugin installation**: use `phi plugin install` with a local directory or a Git URL with optional `@version`; `phi plugin remove` deletes the named user plugin copy, even if placed manually, without touching its source.
- **`phi plugin list`**: show discovered Lua plugins and paths without running plugin code.
- **`phi plugin init`**: scaffold a Lua plugin with a working example tool in the current directory without overwriting an existing entry.
- **Lua plugins**: drop a package into the project's `.phi/plugins` or `~/.phi/plugins` and its `setup(phi)` registers tools (live in every session), endpoint models that stream through the normal SSE client path (`ollama/<model id>`), and `phi.chat` models whose Lua `stream(request, emit)` produces the event stream itself; project plugins win over same-named user-level ones
- **/init**: investigates the repository and writes an `AGENTS.md` project-context file; an existing one is refined, not replaced

### Removed

- Removed the PXB extension/plugin runtime, SDKs, CLI, and documentation.

### Changed

- Lua plugins use less CPU and memory for host callbacks, array-heavy tool inputs, long conversation histories, and streamed replies.
- Model requests reuse prepared tool schemas without sharing mutable request data between turns.
- Lua chat plugins can recover from rejected output events without those events altering the final reply.
- Lua plugins now run with lug's complete standard library, including filesystem,
  networking, package management, coroutine, cryptography, and debugging APIs. Plugins
  are not sandboxed and must be trusted code.
- `/diff last@N` now reviews the Nth most recent commit, so `last@1` is the
  current behavior and `last@2` / `last@3` review earlier commits.
- Sub-agent blocks in the transcript restyled: the role now trails the label
  as a quiet `⟨role⟩` tag instead of a filled pill, nested tool rows use
  compact `├─` connectors, and running jobs show a live tool count.
- Sub-agent jobs now wait in a FIFO queue when the concurrency limit is full.
  The limit is configurable with `agents.max_concurrent` in `~/.phi/config.yaml`.
- The `agent_spawn` guidance now defines a structured prompt contract with
  explicit context, scope, acceptance, verification, and reporting requirements.

### Fixed

- Lua plugins install dependencies in their own `.lug` directory, independent of the launch directory and other plugins.
- Lua plugin tools publish valid JSON Schema for enum arguments.
- Concurrent calls to a Lua plugin tool no longer race when it returns a shared result table.
- The status indicator no longer goes blank while waiting for the model's reply
  between tool calls; Esc can now cancel during that window too.
- `grep` and `find` no longer return files from the `.git` directory (sample
  hooks, logs, refs), which could use up the result limit. A `path` inside
  `.git` still works.
- An error that an OpenAI-compatible provider sends inside the stream, after the
  HTTP 200, now fails the turn with the provider's message. It used to be
  dropped, so a cut-off reply counted as complete and `phi run` exited 0
  ([#784](https://github.com/pulseaiclub/phi/issues/784)).
- An error that Gemini sends inside the stream, or that any provider sends as
  plain JSON with HTTP 200, now fails the turn too. It used to end as a complete
  reply, cut off or empty. A late error from OpenAI's Responses API now shows its
  message ([#787](https://github.com/pulseaiclub/phi/issues/787)).

### Security

<!-- Released section -->
<!-- Don't change this section unless doing release -->

## [0.30.7] - 2026-12-21

### Added

- Sub-agent roles are defined by markdown specs, not hardcoded switch
  statements. The built-in `explore` / `review` / `worker` prompts live in
  `internal/job/agents/*.md` (frontmatter: `name`, `description`, `tools`;
  body: the role prompt), and you can define new roles — or override a
  built-in by using its name — by dropping `*.md` files into
  `<project>/.phi/agents/` or `~/.phi/agents/`. Project specs win over user
  specs, which win over built-ins. `tools:` lists individual tool names
  (`read`, `grep`, `find`, `ls`, `bash`, `edit`, `write`) applied in order; a
  spec without `tools:` falls back to the read-only set. Custom roles appear
  in `agent_spawn`'s role list and the system prompt and inherit the parent
  model.

### Removed

### Changed

- A sub-agent job whose role spec no longer resolves at run time (file
  deleted or invalid after the role was admitted) now fails with a clear
  error instead of silently running the `explore` role.

- Sub-agent roles now render as capitalized badges with a shaded green
  background and a light-green foreground (≥4.5:1 contrast), so badge text
  stays readable on light terminals; their task labels are unchanged.
- Sub-agent progress fan-out is lock-free: `Manager.emitProgress` reads a
  copy-on-write subscriber snapshot with one atomic load, so four live jobs no
  longer serialize on the manager mutex (~40x aggregate emit throughput).
  `Manager.Subscribe` now returns a `*Subscription` whose `Updates` channel is
  never closed by the manager — consumers select on `Done` instead, which is
  what makes lock-free sends race-free by construction.
- The controller's progress dedup no longer boxes signatures into a sync.Map
  per event: the hot check is allocation-free.
- Dropped the feature strip under the README badges in all six languages. The
  keywords were a keyword soup; the feature summary below the screenshots
  already carries them.

### Fixed

- The slash-command menu now spans the full terminal width, so its right border
  aligns with the chat input instead of stopping two columns short.
- Cancelling `agent_wait` now also requests cancellation of the corresponding
  sub-agent, while explicit wait timeouts still leave the sub-agent running.

### Security

## [0.30.6] - 2026-12-15

### Added

- The `/code` viewer moves by Vim word: `w`/`W` forward and `b`/`B` back,
  punctuation runs are words of their own, empty lines stop the motion, and
  the uppercase forms treat every run of non-blank characters as one word.
- The `/code` search washes every hit of the live query in the file body, the
  caret lands on the hit itself instead of the line's indentation, and a query
  containing an uppercase letter switches to exact-case matching (smartcase).
  `n`/`N` now walk hits rather than lines, so two matches on one line are two
  steps apart and the `2/5` counter counts hits. Typing on only retests the
  lines already matched, so large files stay responsive per keystroke.
- The `/diff` review pane now runs the same search engine: hits wash inside the
  rows (code, headers, and file paths), smartcase applies, `n`/`N` step
  hit-wise with a `2/5` counter beside the location, and the jumping anchors on
  the row where `/` was pressed instead of always restarting at the top. The
  engine lives in `internal/util/codesearch`, shared by both panes.

### Removed

- Removed the `workdir` parameter from `agent_spawn`. Sub-agents now start in
  the parent session's working directory.
- `/diff` no longer accepts raw git: `HEAD`, `--staged`, `--cached`, arbitrary
  revisions and ranges, bare file paths, and the `/diff -- <argv>` passthrough
  are gone. Run those through `!git ...`.

### Changed

- The README is now a short front page — logo, badges, install, first run, a
  feature summary, and a link to every docs page — instead of a second copy of
  the manual. User-facing detail lives at
  [usephiagent.com](https://usephiagent.com/docs/getting-started/). The docs
  site gained a Tools page and the missing `/shot`, Mermaid, and search
  documentation; the other language READMEs were rewritten to match.
- Removed assets no tracked file referenced: the old `/diff` screenshot and
  the orphaned sponsor art (`assets/infistar*.png`, `assets/sponsor/`). The
  performance charts stay — the docs site now shows them.
- `/diff` takes one unified grammar, `/diff [local|staged|last] [@path ...]`.
  `local` shows every uncommitted change (staged, unstaged, and untracked),
  `staged` the index, and `last` the most recent commit. Paths always use
  `@path` and are literal pathspecs, so a file named like a branch stays a
  file. The overlay title uses the mode names (`Local changes`, `Staged
  changes`, `Last commit`); old spellings such as `HEAD` and `--cached` are
  rejected as unknown modes instead of prompting for a replacement.

### Fixed

- The `/code` caret was drawn one column left for every tab in front of it
  on tab-indented lines, so a `w` onto the `(` of `\tsync()` showed the caret
  on the `c`. The caret column now counts a tab as the cell it is painted in.

### Security

## [0.30.5] - 2026-12-10

### Added

- `/shot` opens a searchable picker for named prompts from global and project
  `shots.md` files, with level-two headings as names and Markdown bodies as
  prompts. Project entries override same-named global entries.
  Selecting a prompt replaces the `/shot` invocation in the current draft
  without submitting it, so submitting sends the selected prompt instead of
  re-opening the picker.
- Pasting an image into the composer works over SSH: kitty's paste-events
  mode (OSC 5522) hands clipboard images to phi as paste events (xui
  v0.2.0), where the old platform clipboard readers (`xclip`, `wl-paste`,
  `osascript`) have no server to reach. The MIME is re-sniffed from the
  bytes rather than trusted, and image gating stays the same; text pastes
  arrive normalized to the regular paste path, and non-image bytes are
  refused with a toast.

### Removed

### Changed

- `/code` and `/diff` now show keyboard shortcuts in a responsive charcoal
  ribbon, with subtle separators and whole-item truncation on narrow screens.

### Fixed

- Tables in the Japanese README render without an empty first column. (#728)
- Sub-agent jobs now publish a reliable terminal update on LLM API failure. The
  originating agent row shows the failure and its error even before `agent_wait`
  returns, instead of remaining visually stuck in `running`. Completed jobs stay
  quiet on the spawn row; their summary appears only when `agent_wait` returns.

### Security

## [0.30.4] - 2026-12-07

### Added

- tui: `/code` renders Mermaid diagrams (`*.mmd`, `*.mermaid`, `*.flow`)
  full-screen as Unicode art, fitted to the terminal and painted with the
  theme's colors, via
  [termaidgo](https://github.com/pulseaiclub/termaidgo). `s` shows the Mermaid
  source, `c` copies it, `h`/`l` pan a drawing wider than the terminal; a file
  that cannot be read or drawn opens on its reason. There is no separate
  `/draw` command: `/code <path>` picks the viewer by extension, and the
  `/code` picker opens a picked diagram the same way.
- Config: `theme` key in `~/.phi/config.yaml` selects the built-in theme the TUI
  starts in (`dark`, the default, `darcula`, `pink`, `terminal`; aliases and any
  case accepted, unknown names refused at load). `phi config` exposes it under
  Appearance, and `Ctrl+S` in settings → theme now saves the highlighted palette
  as the startup theme.
- docs: add Korean README translation (`README.ko.md`) and link it from `README.md`, `README.zh-CN.md`, `README.tr.md`, and `README.ja.md`.
- docs: add Russian README translation (`README.ru.md`) and link it from `README.md`, `README.zh-CN.md`, and `README.tr.md`.
- tui: offer a "Switch model & retry" action in the error-recovery dialog when multiple models are configured.
- Extension UI effects are now composable on the host. `internal/extension/ui`
  gains `Interceptor` / `Chain` (layered rewriting, dropping, auto-answering),
  `Multi` (fan-out), a `Kind` level normaliser and the ready-made `MinLevel`,
  `AutoConfirm` and `Log` layers. `ext.NopUI` is the deny-by-default leaf; the
  kernel now guarantees a non-nil `ext.UI` for every handler context.
- Extension handlers can now request a host-rendered choice list or text input,
  with password masking, and publish keyed progress updates in the Go, Rust, and TypeScript SDKs.
  Progress renders in the TUI footer; headless mode refuses modal UI requests.

### Removed

### Changed

- Sub-agent labels now use the theme's bold identity color for better readability.
- `/diff` paints diffs with a tinted wash instead of a green/red foreground:
  added and deleted rows sit on a dim tinted wash that spans the gutter, and
  changed words inside a replacement line get a brighter block rather than
  reverse video (palette themes keep foreground-only rows and reverse-video
  marks). File headers show the git status letter with right-aligned `+N -M`
  totals; hunk headers mute the ranges and highlight the function context.
  Bare `--- a/x` / `+++ b/x` sections (diff(1), `git diff --no-index`, the
  edit tool) now parse, naming the file after the path the producer wrote
  ahead of it.
- The skill catalog and `/skill` selections now give the agent `skills://` URLs
  instead of filesystem paths. Skill reads keep the URL in the TUI tool row
  and show the backing path in the `@file` header for shell commands.
- `phi run` now forwards extension toasts to stderr (`ext <level>: <message>`)
  instead of dropping them. Confirms stay refused in headless mode.

### Fixed

- `edit`: a single-line `*** SM:FIND` no longer anchors across a line break. The
  whitespace-insensitive match reads `|` + newline + `|` as `||`, so a FIND
  quoted with one pipe too many landed on the previous line's last character
  and merged two lines. Such a FIND now stays on its own line or fails closed;
  multi-line FINDs are unchanged.
- Extension dialogs and the error dialog now close an open `/diff` or `/code` viewer, so the dialog is visible and answers keys. Pasting into an extension input dialog fills that field (masked for password prompts) instead of the chat draft; other dialogs ignore pasted text.
- Extension choice lists no longer skip an option on terminals that report key releases.
- Extension reload keeps the running extension available when a transport factory returns no replacement.
- `/diff` now shows a short, user-friendly toast outside a Git repository
  instead of exposing Git's raw error output.
- `/branch` now requires a Git worktree and shows a short, actionable message
  instead of exposing Git's raw error output outside a repository.

### Security

## [0.30.3] - 2026-11-30

### Removed

### Changed

- docs: `doc/project-layout.md` now lists every package under `internal/` and all
  three author SDKs (`ext/go`, `ext/rust`, `ext/ts`), and no longer claims the job
  manager lives in `internal/agent/`.

### Added

- docs: add Turkish README translation (`README.tr.md`) and link it in `README.md` and `README.zh-CN.md`.

### Fixed

- Markdown: fenced code blocks no longer render language labels such as `go` or
  `text`, so selecting a block does not copy the label as extra content.
- Compaction: fail with a clear error when an OpenAI-compatible gateway answers
  with content parts instead of a string, instead of reporting an empty summary.
- Gemini: compaction summaries no longer include `thought` parts; a summary
  made only of thoughts counts as empty unless the response was truncated.
- Models: switching to or restoring an unconfigured model drops a stale
  preset binding and falls back to a thinking level the model supports.
- Thinking: `think_enabled: false` now sets the level to `off`, the composer
  label and thinking picker show `off` whenever thinking is disabled, and
  vendor Messages requests no longer send `output_config.effort` when the
  level is `off` or unset.
- Claude and vendor presets that require thinking preserve signed `thinking`
  blocks across tool calls even when the session has thinking turned off.
- read: an `offset` past the last line now reports how many lines the file has
  instead of returning a bare `@file` header, and a trailing newline no longer
  counts as an extra empty line.
- Markdown: tables in the transcript and agent blocks now wrap their cells and
  shrink their columns to the container width instead of overflowing it.

### Security

## [0.30.2] - 2026-11-27

### Removed

### Changed

- Models: sync built-in preset context windows, output limits, and image-input support from `models.dev` via `make sync-models` (`internal/project/model/specs_gen.go`).
- The composer's `@` / slash picker no longer hardcodes its selection colors:
  the highlighted row uses the shared `Selection` theme roles like the list
  picker and config form, so themes such as Pink no longer show an off-palette
  blue selection bar.
- Composer pickers (`@` / `/` / `?` / `!`): restyle the floating list so the
  selection bar sits a cell inside the frame with blank rows above and below
  the list, and the highlighted hint stays readable on the selection bar.
- Raise the provider response-header timeout from 3 to 6 minutes, so slow
  long-context requests are not cut off before the stream starts.

### Added

- Config: prefill unset `context_window`, `max_tokens`, and `image_enabled`
  fields in `phi config` when fetching `/models` from endpoints that report
  model metadata (OpenRouter, Anthropic, Gemini, vLLM, and compatible proxies),
  and support fetching Gemini `/v1beta/models`. Advertised token limits
  only override existing preset limits when the gateway reports a smaller value.
- Models: add built-in presets for Claude Fable 5.2, Claude 5.5
  (Opus/Sonnet/Haiku), and Claude 4.6 (Opus/Sonnet) with adaptive thinking,
  GPT-6.2 (Astra/Sol), GPT-6.1 (Sol/Terra), and GPT-6 Luna, Gemini 4
  (Carbon/Argon/Neon/Hydrogen) and 3.8 Flash, GLM-5.4, and Kimi K3.1 Pro,
  synced from `models.dev`.

### Fixed

- Gemini: keep each tool call's `thoughtSignature` and send it back on the same
  `functionCall` part in the next request, so Gemini 3+ models no longer reject
  tool-call follow-ups with `400 INVALID_ARGUMENT`. A step in the current turn
  whose first call has no signature (history from another provider, or a session
  saved before this fix) gets Google's `skip_thought_signature_validator`
  placeholder instead.
- Compaction: sync model input limits from `models.dev` (such as the 922K input
  cap on 1.05M-context GPT presets) and use the input limit for proactive
  compaction and footer context pressure while keeping the full context window
  for summary output caps.
- Terminal: upgrade xui to v0.1.10 so overwriting the continuation column of a
  wide glyph truncates it, keeping overlay borders intact next to CJK text.

### Security

## [0.30.1] - 2026-11-21

### Removed

- `!git commit -m` no longer sends changes to the model to suggest a commit
  message. Local shell completions are unchanged.

### Changed

- Command Palette now uses the shared list picker with a dedicated command-list
  style: stable width, left-aligned rows, visible secondary descriptions, a
  full-row selection bar, and centered placement in the transcript area.
  Nested commands, disabled entries, and save confirmation remain supported.
  List pickers share two common fields (name and core description) with a fixed
  two-cell column gap. Column widths are measured across the whole list; both
  columns align left within a twelve-row list area. Branch names are capped at
  thirty columns so long refs cannot displace commit subjects. Filtering keeps
  the panel width and column positions; the panel height follows the result
  count, so the panel re-centers vertically as it shrinks. Panels use quiet
  square borders, separate titles, and a gap above the list.
- Extensions receive the active session ID and working directory in their initial handshake,
  including when resuming a session or using `phi run`.
- Bash commands now get shell syntax highlighting in the transcript — the
  `$ command` title row and bash rows inside the agent tool tree — with token
  colors mapped to the active theme.
- docs: the zh-CN README matches the English one again for the `/diff` table, the
  commands table, the keyboard shortcuts, the extension SDK list and the
  `agents.models` paragraph.
- docs: the zh-CN README's resource table and its measurement note now match the
  English README: 54k lines (49k non-blank) in 345 files, 84 packages, 8 direct
  dependencies.

### Added

- `/compact` compacts the session context on demand instead of waiting for the
  automatic threshold, and reports the outcome (compacted, nothing to compact,
  failed) as a toast. Extension `session_compact` handlers see `reason: manual`
  for it.

### Fixed

- The branch label refreshes after an external checkout when phi starts in a
  repository subdirectory.
- Command Palette: `thm` finds `theme` again (subsequence search), Tab moves
  the highlight instead of firing the highlighted row, submenu rows keep
  working across an extension sync, the save shortcut stays visible on narrow
  terminals, the selected branch keeps its current-row hue, a short terminal
  can no longer collapse the open palette to an empty box, and clicking the
  draft below an open palette can no longer take the keyboard.
- List picker: a save or delete confirmation no longer fires on a different
  row when a refresh swaps the list mid-confirmation, and rechecks its
  per-row guard before saving.
- Sub-agents palette: a configured model named `inherit` no longer collides
  with the synthetic `(inherit parent)` row.
- Updated the Go, Rust, and TypeScript SDK comments to describe tool-call
  interception before execution without referring to the removed permission gate.
- MCP: match a stdio response to its request id. A server-initiated request
  or a late reply to a timed-out call is no longer returned as the current
  call's result.
- `find` no longer reports "results limit reached" when the total number of
  matching files equals the requested limit.
- `find` caps `limit` at 10000, so a huge value can no longer reach fd as a
  negative `--max-results`.
- Compaction preparation no longer indexes an empty session path. Manual
  compaction can reach a fresh session, where a cut on an empty entry list
  panicked.

### Security

## [0.30.0] - 2026-11-17

### Removed

- Removed the built-in permission policy, permission configuration, approval UI, and `--yolo` flag. Tool calls now run through the normal extension and execution pipeline.

### Changed

- Permission policies can be implemented by extensions through tool-call interception, blocking, and input rewriting.
- docs: the `go get` examples for the `ext/go` SDK name v0.25.6, the current tag,
  instead of v0.21.0.
- urls: an explicit `?limit=` outside 1-1000 now fails with the message that
  names that range, instead of the struct-field wording that also allows zero.
- MCP: compact tool summaries mark required params with a `*` name prefix
  (`*owner:s`) and the system prompt legend explains the notation
  (`s`/`n`/`b`/`o`/`a`/`?`/`{enum}`/`*`).

### Added

- Added a project-specific [Code of Conduct](CODE_OF_CONDUCT.md) covering
  participation, reporting, moderation, and appeals.
- `phi run --model NAME` selects a configured named model for one headless run,
  with precedence `--model` > config model > `PHI_MODEL`. An unknown name
  exits with code 3 and lists the configured models.
- `phi mcp list` gains an aligned `TRANSPORT` column: stdio commands and HTTP
  URLs are distinguishable, and an unrecognized transport value is shown as-is
  instead of being mislabeled `stdio`.
- `phi plugin list` prints an `ID  VERSION  SOURCE  PATH` header with aligned
  columns, matching `phi mcp list`.

### Fixed

- Compaction: report which entry index lacks an ID instead of a bare
  "session needs migration" message, so the user can identify the affected
  session entry.
- MCP: accept an SSE response framed as `data:{...}`, without the optional
  space after the field colon, instead of failing with `parse http body`.
- `phi run` rejects stray positional arguments with a usage error (exit 3).
  An unquoted `phi run -p fix the bug` used to send only `fix` to the model,
  silently dropping the rest of the prompt, and exit 0.
- `phi sessions`, `phi mcp list`, `phi mcp doctor`, `phi plugin list`,
  `phi config`, and `phi update` reject stray positional arguments with a
  usage error (exit 3). A mistyped subcommand such as
  `phi sessions delete <id>` used to list sessions, delete nothing, and exit 0.
- Installer scripts no longer say that `phi config` opens a browser; it opens the
  terminal configuration editor, as the README describes.
- `phi mcp doctor` with an empty or missing `mcp.json` now prints the same hint
  as `phi mcp list` and exits 0, instead of `FAIL (none) no servers in mcp.json`
  and exit 1.
- Align the `phi plugin` example in the root help text.
- `phi sessions remove` prints the full resolved session id instead of echoing
  the id or prefix the user typed.
- Only abbreviate the home directory and its children with `~` in TUI paths;
  similarly named sibling directories now retain their actual paths.

### Security

## [0.29.9] - 2026-11-12

### Removed

- `agent_cancel` tool. `agent_wait` without `timeout_sec` blocks the turn until
  the job finishes, so the model never got a turn to call it; hung sub-agents
  now run until the session closes, which cancels all live jobs.

### Changed

- Pickers now show a separator below the search field to distinguish filtering from results.
- `/code` now opens a searchable file picker, with filenames and directory paths
  in the shared name/description layout. Selecting a file opens the source viewer; explicit
  `/code path[:line]` and `/code @path` still work.

### Added

- The compaction marker in the transcript now expands to show the summary that
  replaced the cut history. Clicking the marker (or Enter, where the block has
  keyboard focus) reveals it, so a user can check what a compaction dropped
  instead of reading the session JSONL. Resumed sessions keep the same row ID,
  and the copy chord returns the marker line plus the full summary.

### Fixed

- Confirmed local branch deletion now uses `git branch -D`, so unmerged and
  squash-merged branches can be deleted without another confirmation.
- Long toast messages wrap to the terminal width instead of being cut off on one line.
- Session previews no longer cut CJK text mid-rune when trimming to the byte
  budget, which corrupted the terminal output of the sessions picker (garbled
  glyphs and misplaced rows). `TruncateBytes` now backs off to a rune boundary,
  so every display path emits valid UTF-8.
- Pasting into a diff review note now inserts text at the cursor and preserves line breaks.
- Close the original HTTP request body when reading it fails before retrying.
- `phi mcp list` now shows the configured URL for HTTP servers.
- Compaction rounds now carry the hook's `preserveData` through, so data a hook
  asked to keep survives when a later round runs on the same session.

### Security

## [0.29.8] - 2026-11-09

### Removed

- Tool-round budgets: the loop no longer caps tool rounds. Removed
  `max_rounds` from config.yaml, the `--max-rounds` flag and exit code 2 from
  `phi run`, the "max rounds" palette entry, the config-UI field, and
  `ErrMaxRounds` itself. Headless runs now exit 1 on any loop error.
- Extensions: removed the `turn_stopping` hook and the `InterceptResp.Continue`
  wire field (PXB tag 12) across the Go host and the Go / Rust / TS SDKs
  (`OnTurnStopping` / `on_turn_stopping` / `onTurnStopping`). Wire event code
  14 is retired; a `tool_result` handler returning `Stop` remains the way to
  end the loop early.

### Changed

- `/new` now lists before `/sessions` in the slash command menu, so the
  frequent "fresh session" action comes first.
- Skills picker moved from the Ctrl+K command palette to a `/skill` slash
  command. Typing `/skill` opens a filterable list overlay (same picker as
  `/sessions` and `/branch`); accepting a row attaches the skill to the next
  turn. The skill no longer appears in the palette root, the list drops the
  blank leading column, and long descriptions elide with `…` instead of a hard
  cut.

### Added

- TUI: `/fork` copies the current session's branch into a new session (new id,
  source recorded as parent) with the same compaction context and switches to
  it; the source file is never touched and stays in `/sessions`. Forking is
  refused while a reply or command is running, and extra arguments report
  usage. Session listings show the fork's source as `↳ <id>`.
  `phi sessions fork <id>` does the same headlessly and prints the new id.

### Fixed

- Resuming a session sends `session_shutdown` to the outgoing extensions before
  replacing their processes, instead of notifying the newly loaded instances.
- Sessions with image or tool entries larger than 8 MiB can be forked, resumed,
  and listed without hitting a per-line read limit. Failed fork reloads remove
  the unused copy and report cleanup errors.
- Child agents no longer overwrite shared extension host session metadata or
  the parent engine's built-in tool list.
- Extension confirmation dialogs restore the prior activity, so idle slash
  commands remain idle after confirmation and expired cancellation statuses
  do not reappear.

### Security

## [0.29.7] - 2026-11-05

### Removed

### Changed

- Splash sphere gradient now follows the active theme (brand identity color), so
  a theme switch repaints the hero. The Dark theme keeps its curated teal.
- Dark theme: composer and panel borders brightened (ANSI 244 → 250) so the
  box edge reads solid instead of a faint hairline on dark backgrounds.
- Agent/model loop errors now open a modal error dialog (Retry / Copy to
  Clipboard / Dismiss) instead of appending a red "Error:" block to the
  transcript. Retry resumes the failed turn without duplicating the user
  message; Esc dismisses. Manual cancellation does not open an error dialog,
  and interrupted streams release the composer. Error actions stay visible
  when long messages must be clipped to fit the terminal.

### Added

- `phi config`: model entries now expose `max_tokens`, including preset defaults
  and editable overrides.

### Fixed

- Cancelling an agent response with Esc after partial thinking or text no longer
  panics when the provider reports an error during cancellation. Cleanup events
  from compaction and tool batches also stop reaching an exited consumer.

### Security

## [0.29.6] - 2026-11-04

### Removed

- TUI: removed the live sub-agent job count from the bottom footer.
- CLI: dropped `phi tui` (pure alias of `phi`), the `PHI_OFFLINE` env var
  (self-documented duplicate of `PHI_SKIP_VERSION_CHECK`), and the duplicate
  `phi sessions list` binding (`phi sessions` already lists).

### Changed

- Permissions: `permissions.mode: allow-all` replaces the boolean
  `dangerously_allow_all`; the old key still loads as `allow-all` and is
  dropped on the next save. `phi run --yolo` maps to the same mode.
  The TUI approval dialog's "Allow All for Every Session" now writes
  `permissions.mode` instead of hand-editing one YAML line.

### Added

- TUI: The model picker shows Ctrl+S once in the bottom border. Press it, then
  Y/Enter to apply the highlighted model and save it as the global default;
  N/Esc cancels in place, like the sessions picker's delete confirmation.
  Enter outside confirmation switches only the current session.

### Fixed

- TUI: A finished model-list fetch stays pending until the config editor
  applies it, so pressing `f` again reports "already fetching models…" instead
  of starting a second request that overwrites the first result.
- MCP: `read mcp://<server>/tools/<tool>` now includes enum values in the
  compact parameter summary (`env:s{dev|prod}`), so the model sees the valid
  choices instead of guessing a value the server rejects. Long enums cap at
  8 values with a `+N` tail.
- TUI: Persist the selected model with each session. Resuming restores that
  session's model, while new sessions inherit the most recently selected one.
  Model changes are append-only records; forks inherit the model on their
  selected branch without rewriting existing conversation logs. Startup uses
  the configured default without scanning past sessions.

## [0.29.5] - 2026-11-02

### Added

- Shell: `!!cmd` runs the command locally like `!cmd` but also adds its output
  to the model context for the next turn. The transcript row is marked `· ctx`;
  a resumed session keeps the row instead of replaying it as a user message.
- TUI: `/branch <name> <base>` creates and switches to a new branch off
  `<base>` (local or remote-tracking; a short base name resolves to
  `origin/<base>` when only the remote side has it). An unknown base refuses
  instead of silently branching off HEAD.

### Fixed

- MCP: Keep full tool descriptions when inspecting tools.

### Security

- Archive extraction: `phi plugin install` / `update`, self-update, and tool
  downloads unpack release archives with in-process Go readers that validate
  every entry path before writing. Parent-directory elements (`../`, `..\`),
  absolute paths, and paths escaping the extract directory are rejected
  (Zip Slip, CWE-22), and zip symlink entries are refused. Extraction no
  longer shells out to `tar` / PowerShell Expand-Archive, which trusted
  archive paths as-is.

## [0.29.4] - 2026-10-30

### Added

### Fixed

- TUI: long bash commands now wrap in full, with continuation lines aligned to
  the command. Wrapping follows the available width only, so command chains are
  no longer split after `&&`, `||` and pipes — that broke arguments mid-token
  and misread quoted or substituted shell constructs. Sub-agent commands keep
  their tree guide and use readable foreground text.
- Sub-agent tool guidance now recommends waiting with only `job_id`, which
  waits until completion and returns as soon as the result is ready, to avoid
  repeated short waits caused by guessing task durations.
- Terminal: upgrade xui to v0.1.9 to correctly detect synchronized output,
  preventing input cursor flicker during animated redraws on supported terminals.
- Models: IDs that pin a build with a four-digit suffix, such as
  `deepseek-v4.1-flash-1017`, now match their preset instead of falling back to
  generic defaults (no thinking, no context window, the default output limit).

## [0.29.3] - 2026-10-27

### Added

- AI commit-message completion in `!git commit -m` uses sev's optional completion
  hook with the staged diff and recent commit subjects; `-am` includes tracked
  working-tree changes. Phi supplies model generation and repository rules. Suggestions use
  the current model and fill the input for review before execution. An empty
  index shows a staging hint instead of silently hiding completion.
- Shell completion uses sev's command specs, flags, paths, and Git arguments,
  with descriptions and fuzzy fallback. It works without command history.
  The former `history.jsonl` shell-history reader, writer, and cache are removed;
  prompt recall and session transcripts are unchanged.
- Models: `max_tokens` sets a model's output limit. Compaction summaries use it
  as their cap; models without it use 16384. Built-in presets for GPT-6 Astra,
  GPT-5.6, DeepSeek V4, Kimi K3 and GLM-5.3 include their limits. See
  [doc/models.md](doc/models.md#output-limit).

### Fixed

- MCP: `tools/list` is followed across pages, so a server that splits its
  tools and returns `nextCursor` no longer loses every tool after the first
  page. Those tools used to be reported as "not found" by `read`, `write` and
  `ls` on `mcp://` even though the server exposed them. A server that repeats a
  cursor, or never stops paginating, now fails with an explicit error instead of
  hanging.
- Windows: starting phi from a shell whose working directory is set through
  the Win32 extended-path prefix (`\\?\C:\...`) no longer crashes at startup.
  The per-directory session storage strips the prefix instead of building a
  file name containing `?`, which Windows rejects; sessions for the same
  directory keep connecting to their existing files. Extended UNC paths
  (`\\?\UNC\server\share`) also retain the ordinary UNC session directory name,
  including when the `UNC` marker uses lowercase or mixed case.
- `grep` prints each file path once with compact line references, merges
  overlapping context without repeating lines, and only reports a match-limit
  truncation when additional matches exist.
- `agent_wait` returns the complete sub-agent final summary instead of cutting
  it off at 12,000 bytes, so the parent receives conclusions at the end of long
  results. Child transcripts remain in the job logs.
- Auto-compaction no longer saves a summary that finishes after the turn was
  cancelled or after new messages landed while it was being written; the
  history stays intact and compaction reports a failure instead.
- When compaction cannot recover a context overflow, the error now also says
  why (for example, the summary hit its token cap) instead of showing only the
  provider's "prompt is too long".
- Auto-compaction on long sessions with reasoning models (for example
  DeepSeek with thinking on) no longer fails with "generation hit the token
  cap" every few rounds. The summary output cap was 0.8 × `reserveTokens`
  (13107), which reasoning and the ever-growing summary shared. Summaries now
  use the model's output limit, clamped so the prompt and output fit the
  context window, and `reserveTokens` only decides when compaction starts.

## [0.29.2] - 2026-10-25

### Added

- Extensions can receive `ModelInvoke` frames past the 16 MiB default payload
  cap. The Go, Rust, and TS SDKs advertise `CapLargeFrames` in the hello
  handshake; the host then raises its send cap to `MaxStreamPayload`
  (256 MiB), so long sessions no longer fail an ext-served model request once
  the serialized conversation history outgrows the old limit. Extensions that
  predate the capability keep the 16 MiB cap and fail exactly as before.
- `/diff` opens the same searchable picker as `/branch`, showing each changed
  file once with its modification type. Select a file to review its complete
  changes relative to HEAD; new files are shown as additions. Escape returns
  to the refreshed list with the filter and selection preserved. Review notes
  are retained for each file.

### Fixed

- Diffs generated for file edits (`util.GenerateDiffString`) now treat a
  trailing newline as a property of the last line. An edit that removed the
  file's final newline was reported as the deletion of a phantom empty line,
  with the old-side hunk range one line too long; a trailing-newline-only
  difference now rewrites the last line with a `\ No newline at end of file`
  marker, matching `git diff`.
- Gemini: send `thinkingConfig` inside `generationConfig`, matching the
  Generative Language REST schema. A top-level field made every Gemini
  request fail with `400: Unknown name "thinkingConfig"`.
- Rust SDK: re-export `phi::PromptTokensDetails`, so extension authors can name
  the type of `Usage::prompt_tokens_details` and report cache traffic from
  served models.

### Changed

- Go SDK: `pxb` no longer exports tagged-field plumbing (`FieldWriter`,
  `FieldReader`, `Walk`, `ByteWriter`, `ByteReader`, `DumpType`,
  `ReadFrameBuf`, `Magic`, the `Wire*` kind constants). None of it was usable
  from outside the package — encoders and decoders are generated — and the
  surviving surface now matches the Rust and TS SDKs: transport
  (`Reader`/`Writer`/`Frame`/`WriteFrame`/`ReadFrame`/`CloneBody`), generated
  messages, and wire constants. `ByteWriter`, `ByteReader`, and `DumpType`
  were unreachable and are deleted outright.
- `!` shell completion now ranks by recency only: it lists project-history
  commands that literally start with the typed text, newest first. The TypeSafe
  Jev judge is gone, so completion works offline and never sends shell history
  off the machine.

### Removed

- TypeSafe System One support: `internal/llm/jev`, `internal/optimizer`, and
  the `PHI_OPTIMIZER` / `TYPESAFE_API_KEY` switches are gone. `!` completion no
  longer needs or accepts an API key.

## [0.29.1] - 2026-10-22

### Added

- Extensions can register models (`RegisterModel`) in two connection modes:
  direct-connect — the host dials `base_url` like a config.yaml entry — or
  extension-served (`Conn: ext`), where the extension proxies or generates
  every request itself and streams deltas back over PXB with cooperative
  cancel. Extension model names shadow same-name config entries and work in
  `/model`, sub-agent role models and the startup palette. Go and Rust SDKs
  are supported (`phi::Model::direct` / `Model::served` in Rust); the wire is
  documented for a future TS port.
- The TypeScript SDK (`ext/ts`, `@pulseaiclub/phi-ext`) now supports model
  registration too: `Extension.registerModel` with direct-connect models or
  served ones (`conn: "ext"` + a `stream` handler). The frame pump keeps
  reading while an async stream runs, so host `ModelCancel` aborts the
  handler's `AbortSignal` mid-stream, like Go's `ctx`.
- Composer recalls the last 10 submitted prompts per project with Up/Down (or
  Ctrl+P/Ctrl+N), persisted under the project's session directory. Slash and
  shell commands are not recorded. Off by default: set `PHI_PROMPT_HISTORY=on`
  to enable it. When enabled, `?` lists the keys.

### Changed

### Deprecated

### Removed

### Fixed

### Security

## [0.29.0] - 2026-10-18

### Added

- `/diff` takes file paths: `/diff @path` (the composer's file completion) and
  bare paths scope the overlay to those files, via a `--` separator so a file
  named like a branch still reaches git as a pathspec. Multiple paths and
  `staged` / `HEAD` / `<range>` combine with them.
- Branch picker: `ctrl+x` then `y` deletes a local branch, refreshing the list in
  place like `/sessions`. Unmerged branches are refused (`git branch -d`).
- Skills: `disable-model-invocation: true` in a `SKILL.md` frontmatter keeps the
  skill out of the system prompt catalog; it stays in the skills panel and is
  still applied when picked there. See [README.md](README.md#skills).
- Models: gateway aliases and explicit `preset` bindings.
- Models: per-model `request_parameters` overrides for all four APIs,
  including compaction.
- Permissions: `permissions.rules` adds rules by tool, kind, command, path, or
  workspace scope. Rules are evaluated strictest-first (`deny` > `ask` >
  `allow`), so one can tighten a policy but never loosen it. See
  [doc/permissions.md](doc/permissions.md).

### Changed

- Anthropic: reduce native-state tracking overhead.
- Config editor: cache resolved rows across redraws.

### Deprecated

### Removed

- Dead code: unused `internal/util/clipboard` text-write path (`CopyText` and the
  Windows UTF-16 writer); copies go through the xui clipboard helper.

### Fixed

- Anthropic: correctly track input and cache token counts in streaming responses.
- Gemini: tool calls carry the arguments the model produced instead of a
  decoded and re-encoded copy. The round trip reordered the keys and rounded
  integers through float64, so a large one reached the API as a different
  number.
- `/diff HEAD <path>` shows that path against `HEAD` instead of ignoring the
  path and printing the whole commit.
- Responses: reject `background: true` before sending synchronous requests.
- Models: prefer the actual model over routing prefixes when matching aliases.
- Models: adapt GLM and DeepSeek thinking to API endpoints; configuration and
  session pickers enforce supported thinking levels.
- Config editor: show resolved defaults and model validation errors.

### Security

- Permission gate: resolve symlinks in existing paths and ancestors when checking
  workspace boundaries and sensitive paths; deny dangling links and other
  unresolvable paths instead of falling back to lexical checks (CVE-2026-108599).
  A dangling sensitive-path prefix blocks file access until repaired.
  These checks do not provide an OS sandbox against concurrent filesystem changes.
- Sub-agents: check inherited and explicit working directories against the
  parent workspace and resolve relative directories consistently. Outside
  directories require approval (denied in headless modes); readonly sessions
  cannot spawn sub-agents. Child operations also obey the parent permission
  gate, including sensitive paths, read boundaries and bash restrictions
  (CVE-2026-108595).

## [0.28.9] - 2026-10-16

### Added

### Changed

### Deprecated

### Removed

### Fixed

- The `@@` ranges in diffs produced by the edit tool now anchor a hunk side
  that carries no lines on the line before it, so a hunk that only inserts or
  only deletes lines reports the ranges `diff -u` and `git diff` would report
  instead of starting one line past them.
- Refresh command palette settings when opening it so the thinking selection
  reflects the active model's configuration after switching models.

### Security

## [0.28.8] - 2026-10-15

### Added

- MCP is reachable through `mcp://` URLs on the regular tools: `ls mcp://`
  lists servers, `ls mcp://<server>/tools/` lists tools, `read
  mcp://<server>/tools/<tool>` shows a compact parameter summary, and `write
  mcp://<server>/tools/<tool>` invokes the tool with the JSON argument object
  as content. Invocations ask for approval through the write gate; browsing
  stays read-tier.

### Changed

- The system prompt's MCP section teaches the `ls` / `read` / `write` URL
  rhythm instead of the removed meta-tools.

### Deprecated

### Removed

- The `mcp_list`, `mcp_inspect`, and `mcp_call` meta-tools; MCP now rides
  `ls` / `read` / `write` via `mcp://` URLs with no extra tools registered.

### Fixed

### Security

## [0.28.7] - 2026-10-14

### Added

- List picker filter line runs commands: a query starting with `!` searches
  the caller's commands instead of rows, Enter dispatches the highlighted one
  (`!fetch origin` passes `origin` as its operand), and KeepOpen commands can
  refresh the rows without closing the overlay.
- Skills load from the Agent Skills locations as well: `~/.agents/skills/` and
  `.agents/skills/` from the working directory up to the repository root, after
  `skill_path` (and after `~/.phi/skills` when none is set). A leading `~` in
  `skill_path` or `PHI_SKILL_PATH` expands to the home directory instead of
  silently matching nothing.

### Changed

- Cache Markdown parsing and text layout for assistant messages, agent summaries,
  and expanded thinking bodies to reduce repeated rendering work.

### Deprecated

### Removed

### Fixed

- `find` and `grep` tool rows no longer repeat the tool name in their details
  (`find find ...` / `grep grep ...`); an empty pattern shows the search path.
- `skill_path: ~/…` loads skills again: a `~` in `skill_path` or
  `PHI_SKILL_PATH` is expanded to the home directory, so it no longer stats a
  directory literally named `~` and quietly finds nothing.

### Security

## [0.28.6] - 2026-10-13

### Added

### Changed

- Box edges read as solid lines instead of hairlines: `Border` is now one gray
  step brighter (`IndexedColor(240)` → `244` in Dark, `#555555` → `#767676` in
  Darcula) for the chat composer, pickers, and panel frames, while staying a
  step under the muted labels those frames embed.
- Conflicting project instructions now resolve by a stated priority ladder
  instead of load order. The system prompt ranks the permission gate and safety
  constraints above the user's instruction for the task, which outranks the
  cwd's `AGENTS.md`, then parent directories, the filesystem root, and global
  `~/.phi`. Each `<project_instructions>` block carries an explicit `priority`
  number, so a user instruction outranks file preferences without overriding the
  gate.

### Deprecated

### Removed

### Fixed

- Picker filters (`/branch`, `/sessions`, diff file picker, settings lists) rank
  by where the query hit: an exact name first, then names that start with it,
  then names that contain it, and last the rows whose detail or commit subject
  merely mentions it. Ties keep the caller's order — current branch, recently
  checked out, newest session — so searching `origin/main` lands on the branch
  named `origin/main` instead of one whose last commit says "merge
  origin/main".
- Sub-agents build their system prompt from their own workdir: a job spawned
  with `workdir` now loads that directory's `AGENTS.md` and reports its cwd
  instead of the spawning process's.
- Sub-agent rows in the transcript name the job (`explore: find auth config`)
  instead of printing its id, and an `agent_spawn` title no longer repeats the
  tool name. A finished `agent_spawn` keeps the label it started with, and
  `agent_wait` / `agent_cancel` rows resolve the job id they were given to that
  same label.

### Security

## [0.28.5] - 2026-10-12

### Added

- Tool-round budgets: configure `max_rounds` for interactive runs, headless runs,
  and sub-agents; adjust the active budget from the settings palette. Session
  overrides survive model switches, and `phi run --max-rounds` overrides config.
- Extensions: reload or unload a single extension from the palette
  (`/extensions`) without restarting the others. A replacement that fails to
  start leaves the old process serving; an extension whose process dies on its
  own is reported as failed instead of staying "active".
- Extension panel: list extensions with live state, drill in to reload/unload.
- Go extension SDK: `ext.EventNames`.
- Sessions picker: delete a session with `Ctrl+X` then `Y`.
- CLI: `phi sessions remove <id>` (alias `rm`).

### Changed

- Extensions: event dispatch serves one cached snapshot (~75ns/2 allocs →
  ~7ns/0 allocs per tool call) with stable extension-name ordering; palette
  commands refresh when extensions reload or unload.

### Deprecated

### Removed

### Fixed

- Find tool on Windows: patterns naming a path segment (e.g. `src/pkg/a.go`) are
  now translated to separator-agnostic regexes instead of relying on fd's glob
  matching, which silently missed them there. Other platforms keep using fd
  globs unchanged.
- Config editor: add a `>` focus marker and bold the active field label so
  keyboard navigation remains visible when selection colors disappear.
- TUI and config editor: detect Windows Terminal's truecolor support even when
  `TERM` and `COLORTERM` are absent, preserving explicit color overrides.
- Extensions: a reload racing an unload could leak a child process that nothing
  could close.
- Extensions: the host sink was rebound without synchronization, so a session
  switch or hot swap could drop or corrupt notifications and confirm frames.

### Security

## [0.28.4] - 2026-10-10

### Added

- Debug toggle in the command palette (settings → debug): turn debug logging on
  or off at runtime without restarting; the toast names the log file.

### Changed

- Command palette submenus mark the current value (model, theme, permissions,
  thinking, debug, sub-agent models) with the same dot the branch picker uses,
  replacing the one-off checkmark.
- Session files store Anthropic continuation state under `provider_state`
  (was `native`). Sessions written by older builds still load, dropping the
  stale signed thinking blocks on resume and falling back to the normalized
  content.

### Deprecated

### Removed

### Fixed

- Report Anthropic stream errors instead of treating partial responses as completed messages.
- Preserve Anthropic thinking across tool calls and resumed sessions ([#267](https://github.com/pulseaiclub/phi/pull/267)).
- `ls` no longer prints a truncation notice when a directory holds exactly `limit` files; the notice only appears when the walk actually stops early ([#285](https://github.com/pulseaiclub/phi/issues/285))
- `Esc` cancels a submitted turn while the request is still in flight, not only
  once the first token has streamed into the transcript.

### Security

## [0.28.3] - 2026-10-05

### Added

- TypeScript extension SDK under `ext/ts` (`@pulseaiclub/phi-ext`): the same
  PXB wire protocol and author surface as `ext/go` / `ext/rust` — LLM tools
  (sync or async), slash commands, intercepts, event subscriptions, confirm
  dialogs, queued submits — with zero runtime dependencies. Byte-level
  compatibility is pinned by golden tests against `ext/go/pxb/testdata`; a
  fake-host suite drives the `examples/` end to end. Extensions ship as a
  `phi.yaml` pointing at `node` (sources run on Node ≥ 23.6, `dist/` builds
  on Node ≥ 20).
- Fast code selection and navigation in `/code`: in-file search (`/`, `n`/`N`),
  goto line (`:`) and paragraph selection (`p`).

### Changed

- `/code`: `p` toggles the paragraph under the caret, and a typed search lands
  on the first match at or below where `/` was pressed instead of following the
  caret down the file. The file's lowercase copy is built once per search
  instead of once per keystroke (~9 ms a character on an 8 MiB file before).

### Deprecated

### Removed

### Fixed

- `/code`: `n`/`N` stepped a stored match index, so a `j`/`k` between two
  searches sent `n` backwards; they measure from the caret now. The status row
  keeps the path, caret and line count beside the match counter instead of
  replacing them with it, and `Esc` in the search prompt puts the caret back
  where `/` was pressed.
- `phi config`: the footer hints now name `d delete`, which deleted a model or
  a bash rule without ever being advertised. The line also drops whole hints
  when the terminal is too narrow instead of cutting the last one mid-word.
- TUI: the context-fill label follows `/model` switches. The window came from
  the startup model and never changed, so a 1M-token model kept reporting fill
  against the default model's window (e.g. 192k).
- TUI transcript: a press on a tool / thinking / bash / agent title row expanded
  the block instead of starting a selection — the block toggled on the press
  itself and consumed it, so a drag that began on a title row copied nothing.
  Blocks now toggle on a click (release without movement) that the transcript
  pane reports once it knows no drag-selection happened.
- TUI transcript: a selection across a title row no longer pastes the `▶` / `▼`
  disclosure glyph — selection copy drops transcript chrome.
- TUI transcript: copying a selection that reached past the viewport dropped
  every row outside it — a message spanning two pages copied only the page on
  screen at release. The selected rows are now rendered on demand, and a drag
  held on the top / bottom row scrolls the transcript so one gesture can reach
  the next page. Blank margin rows around short content are no longer pasted.

### Security

## [0.28.2] - 2026-10-04

### Added

### Changed

- `edit` now takes a sloppy anchored payload (`*** SM:EDIT` / `*** SM:FIND` /
  `*** SM:PUT`|`*** SM:AFTER`) with whitespace-tolerant matching, atomic
  multi-file apply, and copy-ready failure payloads. It replaces hashline
  range edits.
- `read`/`grep` drop hashline chrome: `@file path` headers and `N|content`
  lines replace `path#TAG` and `N#hash|content`.
- `edit` syntax errors now report like a compiler: `error[SM103]` with the
  payload line and column, the failing line with a caret under the offending
  span, and one `help:` line with the fix. Misspelled headers, stray selection
  markers, and empty file sections are diagnosed instead of silently read as
  file content.
- `edit` teaches its own failure modes: the description gains an
  `<anti-patterns>` block (a second action with no `FIND` of its own under a
  used-up `PUT`, a body line that spells a header, a selection missing its
  divider) and a `<critical>` recap, and the diagnostics those shapes hit now
  name the repair instead of the mistake. `edit_test.go` runs both blocks
  through the parser, so the description cannot advertise a payload the engine
  rejects.
- Renamed `/clear` slash command to `/new`. It starts a fresh session (new
  id, empty transcript) and leaves the previous one resumable via
  `/sessions`; the old name implied wiping the current conversation.

### Deprecated

### Removed

- Hashline `edit` (file TAG + `LINE#HASH` range edits) and the line/file hash
  helpers behind it.

### Fixed

- Anthropic thinking requests no longer exceed max_tokens: Medium levels and
  above sent budget_tokens (8192/16384) at or above the fixed max_tokens (4096),
  which the API rejects. max_tokens now reserves a 4096-token answer allowance
  beside the thinking budget. Budget constraints, including a missing budget
  with thinking enabled, are checked after request hooks run.

### Security

## [0.28.1] - 2026-09-30

### Added

### Changed

- Splash sphere now uses the aurora gradient instead of always green.
- System prompt drops the "in a shared workspace" wording; it carried no signal.
- System prompt reserves `bash` for real binaries and short fact pipelines;
  file inspection belongs to `read`/`grep`/`find`/`edit`.

### Deprecated

### Removed

- `agent_list` tool: it returned every job on disk instead of the current
  session's, duplicating `agent_wait` (which returns status + summary in one
  call). The backing `Manager.List` / `HandleList` are gone too. (agent, job)

### Fixed

- Compaction no longer saves a blank model summary as the session checkpoint:
  a finished generation that carries no text fails the compaction instead of
  replacing the history with whitespace. An empty-history refresh whose old
  summary contains only a file list now uses "No prior history." as the summary
  text and preserves the tracked file list.

### Security

## [0.28.0] - 2026-09-28

### Added

### Changed

- `phi config` is now a full-screen terminal editor (`internal/tui/configui`)
  instead of a loopback web page. The form edits the same keys with inline text
  fields, choice pickers (model list, thinking level, api, permission mode),
  tri-state toggles, and expandable bash allow/deny rule lists. Nothing is
  written until a save, and the previous file is kept as `config.yaml.bak`.
- The editable config schema moved to `internal/project` (`project.ConfigDoc`,
  `ReadConfigDoc`, `Save`, `Validate`). The runtime parser and the editor now
  share one definition instead of two hand-kept copies, and empty `api_key` /
  `base_url` values are omitted when a file is written.
- The `phi config` form gives its two columns one job each: labels and values the
  file does not set share a single quiet tone, real values are body text, and
  state (`on`, `default`, `not set`) is the only thing that spends a color. The
  label column no longer relies on `Dim`, which terminals render anywhere from
  soft to invisible, and a filled `api_key` now reads as data instead of as an
  empty field.

### Deprecated

### Removed

- The embedded HTML config page and its `/api/config` and `/api/models`
  endpoints, along with the local HTTP server, origin checks, and browser
  launch that served them.

### Fixed

- `diff` pane notes no longer persist. `i` / `x` / `a` keep working, but drafts
  live in the overlay's memory instead of `.phi/review.json`, and switching
  diffs drops them. The store was per project and outlived the session, so a
  later `a` re-sent comments the agent had already answered.

- Compaction preserves the previous summary when the history bucket is empty,
  including mid-turn cuts that only summarize the current turn prefix. Inherited
  file-operation lists are refreshed once instead of accumulating duplicate blocks.
- Picker hints (`/` commands, `@` files, `?` shortcuts) now start in one shared
  column instead of trailing each label's own length.
- `phi config` model headers now sit on the same grid as every other row: the
  model name owns the label column (truncated when it does not fit) and the
  `default` badge plus the api/context summary share the value column. A long
  name used to reach into the summary and eat the badge's last letter.

- The `phi config` confirm modal read its arrows backwards: `↑`/`←` selected No
  and `↓`/`→` selected Yes, so pressing a key in the visible direction looked
  dead. The keys now pick the row above / below like every other decision
  panel, and the footer says `↑↓ move` instead of pointing at a horizontal axis.

### Security

## [0.27.6] - 2026-09-27

### Added

- `!` shell commands complete from project history: typing `!git s` ranks recent
  commands with Jev and lists the completions above the composer. Tab (or Enter on
  a row that differs from what was typed) fills the highlighted command; a single
  literal prefix match needs no judgement call. Requires `TYPESAFE_API_KEY`; without
  a judge the picker stays closed, and `PHI_OPTIMIZER=off` disables the
  feature even with a key configured.
- `internal/optimizer/suggest`: history-based command completion with prefix
  filtering and Jev candidate ranking plus a separate completion-confidence
  judgement. A single prefix match skips the model call; fuzzy suggestions must
  pass confidence thresholds, and only the rows above the minimum score are listed.
- User `!` shell commands now share persistent history across sessions in the same
  project, including start time, working directory, and known exit status.
  Failed and canceled attempts are recorded; history write failures show a warning.

### Changed

- `ext/go/pxb` message payloads are generated from `ext/go/pxb/schema.go`
  (`make generate`, gate: `make generate-check`). Field tags now live in one
  place instead of four, and the wire bytes are unchanged. Encoders reserve the
  exact payload size, so a typical message allocates once instead of growing its
  buffer (InterceptReq encode: 5 allocs / 248 B before, 1 alloc / 112 B after).

### Deprecated

### Removed

### Fixed

- The compaction threshold is checked before every request, not only when a turn
  ends. A turn that keeps calling tools could grow past the configured
  `context_window` while it ran: the next check happened after the model stopped
  calling tools, and overflow recovery needed the provider to reject the request
  first. The pre-request check sizes the context from the last reported usage
  plus an estimate of everything appended since, so a long turn is summarized
  before the next request goes out rather than after the window is already
  exceeded.

- Compaction summaries say that they are summaries. They re-entered the context
  as plain user messages, so retired instructions inside one — a constraint from
  an earlier turn, the summarizer's own next steps — read to the model as a fresh
  request. They now arrive with a "the conversation history before this point was
  compacted" lead-in and a `<summary>` wrapper.

- Compaction summaries list the files touched by the turn the cut lands in. A
  mid-turn cut summarizes the turn prefix, but its file operations were never
  collected, so the handoff summary reported edited files as read-only (or
  omitted them) and the resumed session could re-read or overwrite that work.
  Read lists are deduplicated too, and the file block follows the summary after
  a single blank line instead of two.

- `@` file search on Windows under MSYS2/Git Bash no longer inserts absolute
  paths: `fd` prints forward slashes there while the cwd keeps backslashes, so
  the root prefix is now normalized (and compared case-insensitively) before it
  is stripped.

### Security

## [0.27.5] - 2026-09-22

### Added

- `/code <path>[:line]`: full-screen source viewer with syntax highlighting, a
  CJK-aware caret (`j`/`k`, `g`/`G`, `h`/`l`), and `v` to select lines then `a`
  to hand them to the chat input. The pane reads files itself, so it answers to
  the same deny list as the tool gate.

### Changed

### Deprecated

### Removed

### Fixed

- Horizontal scrolling no longer drops characters from the middle of a
  wide-glyph (CJK) line in the diff and file views.

### Security

## [0.27.4] - 2026-09-20

### Added

- `/branch`: pick a working branch from the composer — name and last commit
  only, `●` for the current branch, Enter runs `git switch` off the UI goroutine
  and the footer branch label refreshes immediately.
- `/branch <name>`: switch to that branch, or create it from HEAD when nothing
  carries the name yet. Remote rows check out the local branch that tracks them.

- TypeSafe System One client support via `internal/llm/jev`.

### Changed

- `/branch` completes with a trailing space, so typed arguments follow the command
  name instead of gluing onto it.

### Deprecated

### Removed

### Fixed

- `grep` no longer hangs on a matched line larger than its read buffer (minified
  bundles, one-line JSON/sourcemaps). Events over 2MB are now skipped with a
  notice instead of deadlocking the tool against ripgrep's stdout pipe.
- The composer border label carries the active think mode: it reads `model::think`
  when think is enabled, and just the model name when it is off.

### Security

## [0.27.3] - 2026-09-17

### Added

### Changed

### Deprecated

### Removed

### Fixed

- Token usage is four disjoint buckets end to end: `prompt` is the input that
  missed the cache, cache reads and writes are counted separately, and the
  context fill comes from the provider's total (or the bucket sum). Earlier the
  context fill was sized from the uncached input alone, so a cache-heavy turn sat
  at 0% of a 1M window, and Gemini, OpenAI Responses and OpenAI-compatible chat
  each split the cache out differently. Compaction now reads the same number the
  composer shows, and `phi run` emits the cache counts alongside `prompt`.

### Security

## [0.27.2] - 2026-09-16

### Added

- Add built-in `gpt-5.5` and `gpt-5.5-pro` presets using the OpenAI Responses API.

### Changed

### Deprecated

### Removed

### Fixed

- Extension RPCs distinguish host requests from replies, bound blocked writes and
  shutdown, and terminate the plugin on in-flight cancellation or timeout.
- Go and Rust SDKs preserve requests received during confirmation dialogs and
  report oversized tool results explicitly. Rust async tools support network IO
  and timers on the SDK runtime.
- Plugin updates use the installed directory independently of the manifest name,
  prepare replacements before moving the working version, and honor explicit
  version pin changes and downgrades.

### Security

## [0.27.1] - 2026-09-15

### Added

### Changed

- Composer pickers: `Tab` completes the highlighted row into the input
  (`/diff`, `@path`, each with a trailing space) instead of moving down, and never runs a command —
  `/clear`-style no-arg commands still run on `Enter` only. The session and
  diff file pickers accept on `Tab` as well. `Shift+Tab` no longer steps back;
  use `Up` / `Ctrl+P`.

### Deprecated

### Removed

### Fixed

- Compaction summaries are capped at a fraction of the headroom they free
  (0.8x `reserveTokens` for history, 0.5x for a turn prefix), and a summary the
  provider stopped at that cap is rejected instead of persisted. A truncated
  summary used to overwrite the session checkpoint and drop every message it
  stood in for, with no way back.

- Compaction now measures the cut budget per message instead of summing the
  provider's reported usage. Each assistant message reports the size of the
  whole conversation up to that turn, so the budget overflowed on the newest
  message: the recent window was never kept, the cut was always mid-turn, and a
  previous summary could be replaced with `No prior history.`
- Compaction no-ops instead of persisting a summary when nothing falls outside
  the recent window.
- Cutting mid-turn (compaction lands inside a turn) now sends a turn-prefix
  summarization prompt with the prefix. The request carried the conversation
  dump and no instruction at all, so the model's continuation — not a summary —
  was what got persisted as the session summary.
- The transcript compaction marker now shows the pre-cut context size
  (`Compacted from 15k tokens`). The count was persisted on every compaction
  entry but nothing ever read it: the marker text was hardcoded in three
  places, and a resumed session dropped the value entirely.
- Resuming a session (`/sessions`) now refreshes the composer token readout
  from the resumed session instead of keeping the previous session's counts;
  sessions without reported usage clear the label.
- Compaction now reads token usage from the persisted entry instead of the
  in-memory message field, which is dropped on load. Resumed sessions were
  seen as having spent zero tokens, so the first auto-compaction summarized
  nothing and context-overflow recovery did not compact at all.

### Security

## [0.27.0] - 2026-09-15

### Added

- OpenAI Responses API route (`api: OpenAIResponses`) via
  `/v1/responses`, for models that no longer speak chat-completions
  (e.g. GPT-5 tool calling).
- Built-in DeepSeek model presets: config entries named `deepseek-flash`
  or `deepseek-v4-pro` auto-fill base_url / context_window /
  image_enabled from the catalog, so only name + api_key is required.
- Built-in Gemini model presets (`gemini-2.5-pro`, `gemini-2.5-flash`,
  `gemini-3-pro`, `gemini-3-flash`) with provider-native thinking
  config (budget for 2.x, level for 3.x).
- Built-in Kimi model presets (`kimi-k3`, `kimi-k2.7-code`) with Moonshot API defaults.
- Built-in GLM presets (`glm-5.3`, `glm-5.3-flash`) on the z.ai coding
  plan, with Preserved Thinking.
- Per-model `think_enabled` / `think_level` config keys and
  `PHI_THINK_LEVEL` env var override.
- Rust SDK (`ext/rust`, crate `phi-ext`): `Context` gains `cwd()`,
  `session_id()`, and `has_ui()` accessors.
- Docs: [Supported models](doc/models.md).

### Changed

- Provider routing uses explicit `models[].api` (`OpenAI` /
  `OpenAIResponses` / `Anthropic` / `Gemini`) instead of guessing from
  model name or base URL.
- Vendor thinking wire shape (DeepSeek `extra_body`, Gemini budget/level)
  lives on model preset request interceptors, not client name matching.
- Rust SDK: PXB messages are built by the declarative `pxb_message!` macro —
  `pxb::Hello::encode()` / `decode()` replace the free `pxb::encode_hello` /
  `decode_hello` functions (and likewise per message type). Wire format
  unchanged.
- `/diff`: an empty overlay names the comparison (`No changes vs <rev>`) and
  reminds that untracked files never show up; git failures collapse to one
  line with the next step (`fetch first`, `open inside the repo`).

### Deprecated

### Removed

- `/resume` slash command — use `/sessions` picker or `phi run --session <id>` instead.

### Fixed

- Windows: `fd` / `rg` installed in `~/.phi/bin` as `fd.exe` / `rg.exe` are
  found again — the bin dir probe now tries the `.exe` suffix, so `find` and
  `grep` no longer report "fd is not available".
- Windows: Git Bash is found for per-user installs
  (`%LocalAppData%\Programs\Git`) and for custom roots reached through the
  Git on PATH (`D:\Git`), instead of falling through to WSL's legacy
  `bash.exe` shim and failing with `execvpe(/bin/bash): No such file or
  directory`.

### Security

## [0.26.0] - 2026-09-10

### Added

- Extensions: `ToolResult.Expanded` opens the TUI tool row by default (e.g. plan
  body). User toggle still wins after the first interaction.
- CI / `make lint-markdown`: markdownlint on `**/*.md`.
- TUI `/diff`: full-screen git diff review (working tree / staged / HEAD),
  line notes in `.phi/review.json`, `a` sends notes to the agent.

### Changed

### Deprecated

### Removed

### Fixed

- Compaction file-op details are a typed `session.CompactionDetails` (not `any`),
  so persist/reload and later compact rounds keep prior read/modified files.
- `/diff`: cursor movement no longer leaves a blue trail on swept rows; help
  overlay no longer fills with selection background. Notes autosave; drop
  unused GitHub-shaped comment fields and the redundant `w` save key.

### Security

## [0.25.1] - 2026-09-10

### Added

### Changed

### Deprecated

### Removed

### Fixed

- MCP HTTP transport: SSE bodies that interleave server notifications
  (e.g. `notifications/message` log frames, no `id`) before the JSON-RPC
  response frame now resolve to the response frame instead of the first
  parseable frame, which previously made `tools/call` return an empty
  result when a server streams log frames before answering.
- Preserve Unicode when copying TUI text to the Windows clipboard.

### Security

## [0.25.0] - 2026-09-09

### Added

- Sub-agents: optional per-role model defaults in `agents.models` (`explore` /
  `review` / `worker`). Palette: settings → agents → models → role → model
  (session-only; `(inherit parent)` clears). Omitted roles inherit the parent
  model. (`project`, `agent`, `tui`)

### Changed

- Sub-agents: child gates use `BashDefault=Allow` (hard deny list still applies), so explore/review/worker can run non-allowlisted shell (`make`, pipelines, tests) without Ask→Deny folding. Role hints and parent spawn guidance emphasize task contracts (recon / review report / scoped implement) rather than allowlisted bash. Hard deny now also blocks piping into `sh`/`bash`.

### Deprecated

### Removed

### Fixed

- Agent: mid-loop context-window overflow (`prompt is too long` and similar
  provider errors) now force-compacts once and retries the stream instead of
  failing the turn cold. A second overflow still fails closed. (`agent`, `llm`)
- Config: `agents.enabled` omitted under an `agents:` block (e.g. only
  `agents.models` set) no longer decodes as false; default stays on. (`project`)

### Security

## [0.24.0] - 2026-09-08

### Added

- Extensions: tools can be marked `Readable` (side-effect-free) via the Go
  SDK `Tool.Readable` or the Rust SDK `Tool::readable()`; the host surfaces
  it as `Definition.Readable`, so a batch of all-readable calls — including
  extension tools — runs concurrently.

### Changed

- Agent: when every tool call in a turn targets a read-only tool
  (`Definition.Readable` — read/grep/ls/find), the calls now execute
  concurrently; results keep call order, and any write-capable call in the
  batch falls back to sequential execution.
- Rust SDK (`ext/rust`): tool `execute` handlers can now be async
  (`Tool::new_async`) — the SDK drives them to completion on a
  single-threaded tokio runtime, so network / IO calls work without blocking
  tricks; sync `Tool::new` handlers are unchanged.
- LLM provider errors now read as one compact line — e.g. `anthropic API error
  (400): prompt is too long` — using the provider's own message instead of a
  raw JSON body, which can no longer flood the terminal or session history.
- TUI: assistant blocks that end in error state render their body in red under
  an `Error:` label, so failures read like tool errors.

### Deprecated

### Removed

### Fixed

### Security

## [0.23.0] - 2026-09-07

### Added

- Gemini endpoints (Google AI Studio / Vertex AI): streaming chat and compaction with tool calling, image input, system prompts, and model thinking surfaced as reasoning. (`llm`)
- `phi plugin list` / `phi plugin update [repo[@ref]] [--check]` / `phi plugin remove <repo>` (alias `rm`): audit and update extensions without manual removal. Install records the GitHub source in `~/.phi/extensions/<repo>/.phi-install.json`; `update` re-resolves that source and swaps the directory atomically (release archive preferred, git clone fallback, pinned tags stay pinned unless overridden). Extensions not installed via `phi plugin install` are left untouched.

### Changed

- Rust SDK (`ext/rust`): tool-schema and confirm-dialog JSON now serializes with `serde`/`serde_json` instead of hand-rolled writers (wire output unchanged; `preserve_order` keeps key order).

### Deprecated

### Removed

### Fixed

- Fix PowerShell installer parsing of checksum mismatch errors.
- Extension footer status (e.g. plan-mode hints) is reset when extensions are reloaded or the model is switched, so stale text no longer outlives the extension subprocess.

### Security

## [0.22.0] - 2026-09-04

### Added

### Changed

- TUI: composer bottom-left status slot now toggles between activity/spinner (busy) and token stats (idle); busy state animates a highlight through the activity text (no block-glyph scan bar); the bottom footer row is reserved for extension status, live jobs, and update hints.
- TUI: chat-input border chrome speaks one ambient voice (path, idle tokens, activity); model Identity remains the sole frame accent; context % escalates to Warning/Destructive only under pressure.
- TUI color dialect: Identity ≠ Success; Title for panel/md structure; ToolName is the sole cool action accent (tools, keybinds, paths, code); Warning/Destructive reserved for risk; default theme is Dark (Terminal stays a compatibility option).

### Deprecated

### Removed

### Fixed

### Security

## [0.21.1] - 2026-09-03

### Added

- Slash commands can declare `NeedsArgs` (Go) / `needs_args` (Rust). Picker accept or bare submit of `/name` leaves `/name` plus a trailing space in the composer so the user can type arguments instead of auto-running and toasting usage. Built-in `/resume` uses this.

### Changed

- Go author SDK nested module now publishes under `github.com/pulseaiclub/phi/ext/go` (imports `…/ext/go/phi`, `…/ext/go/pxb`; tags `ext/go/vX.Y.Z`), matching its repo location `ext/go/` so proxies can resolve it.

### Deprecated

### Removed

### Fixed

- Publish Rust crate workflow: write `exists` to `$GITHUB_OUTPUT` so `cargo publish` actually runs when the version is new (previously the step was always skipped).

### Security

## [0.21.0] - 2026-09-03

### Added

- Extension tools can set `DetailFromArgs` (Go) / `detail_from_args` (Rust) so the TUI shows a one-line summary instead of raw JSON args before execution.
- `phi plugin install` prefers a GitHub Release archive for the current OS/arch (`{repo}_{version}_{goos}_{goarch}.tar.gz`, same layout as `phi update`), with optional checksum verification; falls back to shallow git clone when no matching asset exists.

### Changed

### Deprecated

### Removed

### Fixed

### Security

## [0.20.0] - 2026-09-02

### Added

- Extension tools can set `TimeoutSec` (Go SDK) / `timeout_sec` (Rust SDK) so the host waits longer than the default 30s RPC budget for slow tools (e.g. HTTP fetch). Clamped to 1–3600s.
- Rust SDK: typed `phi::Schema` builder for tool parameters (replaces raw `Vec<u8>`), staying zero-dep instead of Codex-style `schemars`.

### Changed

- TUI chrome consistency: shared glyph/hint dialect (`internal/components/chrome`), unified ask/continue/confirm option rows, `Theme.Identity` for model/user/bash chrome (separate from Success status), and aligned transcript expand indent / status suffixes. Permission/continue/confirm overlays navigate with arrows only (no Alt+N accelerators). Sessions list picker uses a wider panel (~90% / up to 112 cols) so previews truncate less.

### Deprecated

### Removed

- Palette command `clipboard copy last message` (`Ctrl+Shift+C`); the key chord still copies selection / last message via the transcript handler.

### Fixed

### Security

## [0.19.2] - 2026-09-02

### Added

- Rust author SDK: zero-dependency `ext/rust` crate (`phi-ext`) — PXB wire protocol (`pxb`) + `Extension` API (`phi`), byte-compatible with the Go SDK via golden fixtures, plus fake-host end-to-end tests. See [doc/extensions.md](doc/extensions.md).

### Changed

### Deprecated

### Removed

### Fixed

### Security

## [0.19.1] - 2026-09-01

### Added

- Publishable Go author SDK: nested module `github.com/pulseaiclub/phi/ext` (`go get …@vX.Y.Z` via `ext/vX.Y.Z` tags). See [doc/extensions.md](doc/extensions.md).

### Changed

### Deprecated

### Removed

### Fixed

- Extension discovery follows symlinked directories (e.g. `.phi/extensions/foo` → `examples/foo`), so linked installs are no longer skipped.

### Security

## [0.19.0] - 2026-09-01

### Added

- **PXB extensions:** native binary extensions speaking a length-prefixed binary protocol (`ext/pxb`) over stdin/stdout. Author SDK `ext/phi`. Layout: `~/.phi/extensions/<name>/phi.yaml` + `exec`. See [doc/extensions.md](doc/extensions.md). Palette: **extensions → list/reload**. Disable with `PHI_EXTENSIONS=off`.
- `phi plugin install <github-repo[@tag]>`: shallow-clone a GitHub repo into `~/.phi/extensions/<repo>/` (requires `phi.yaml` + compiled binary).
- Extension full chain: `user_input`, `turn_stopping`, `session_compact` intercepts/events; `SubscribeEvent` with payload; `SendUserMessage` host request.
- Extension **Confirm** dialog (blocking RPC).
- `/sessions` opens an opaque filterable session picker (Enter resumes); no longer prints into the transcript.

### Changed

- TUI: `agent_spawn` / `agent_wait` tool rows show role in the detail line (`explore · …`).
- **Breaking:** Shell `plugin.json` hooks (`internal/hooks`, `PHI_HOOKS`, `.phi/hooks`) are removed. Rewrite policy as extensions (migration table in doc/extensions.md).
- **Breaking:** Yaegi-interpreted `.go` extensions are no longer loaded. Migrate to PXB binaries + `phi.yaml`.

### Deprecated

### Removed

- Extension **ShowPane** / **UpdatePane** / **ClosePane** / `OnPaneAction` (and `internal/tui/extpane`). Prefer Ctrl+K-style overlays for list UIs.
- Shell hook plugins (`plugin.json` + `type: "command"`), `doc/hooks.md`, and related TUI **hooks →** commands.
- Yaegi extension loader (`github.com/pulseaiclub/yaegi` dependency).

### Fixed

- `/resume` closes the previous extension runner and rebinds host UI (was leaking subprocesses and dropping Notify/Confirm).
- Controller `Close` and headless `phi run` shut down extension subprocesses; TUI defers `ctrl.Close()` on exit.
- Extension `Notify` / status frames now reach the TUI (`Proc.onNotify` wired in `Runner.Bind`).
- Slash-command `Submit` from PXB `CommandResponse` is delivered to the composer.
- Extension handshake registration respects the handshake timeout (no longer only checked between blocking reads).
- `session_before_switch` toast without cancel is published (previously only on deny).
- SDK command handlers receive a usable `ctx.UI` (maps to `Notify` / `SetStatus`).
- `OnToolResult.Stop` now ends the agent loop (was discarded in the executor).
- Duplicate `turn_end` from the TUI controller removed (engine owns turn indices).
- Session ID / previous / target fields ride on lifecycle `EventNotify`; host pushes `SessionMeta` after `/new` / `/resume`.

### Security

## [0.18.1] - 2026-08-28

### Added

### Changed

- **Breaking:** `plugin.json` hooks use an event-map shape (`PreToolUse`, `PostToolUse`, … + `type: "command"` shell commands). Legacy flat `pre_tool` / `run` manifests are no longer accepted. Phi extensions: `SessionShutdown` (leaving the active session; `SessionEnd` is a deprecated alias), `SessionBeforeSwitch`, `PostTurn`, and `Command` slash hooks. See [doc/hooks.md](doc/hooks.md).
- Hooks: drop unimplemented `plugin.json` fields (`if`, `once`, `statusMessage`, `asyncRewake`) until needed.

### Deprecated

### Removed

### Fixed

- `/resume` and `/clear` now replay tool executions (with their styled rows) instead of dropping them.

### Security

## [0.18.0] - 2026-08-27

### Added

- Composer shortcut help: type `?` at the start of the input (like `/` commands); Esc closes the picker.
- `Ctrl+A` / `Ctrl+E` move the composer cursor to the start/end of the current line.
- `Ctrl+U` clears the composer input, pending images, and pending skills.
- Per-model `image_enabled` config key; the composer blocks clipboard and `@` image attach and shows a warning when the active model does not support images.
- `make check` runs `deadcode -test` against a baseline so new unreachable functions fail CI without blocking on known legacy dead code.

### Changed

- Splash hint now shows `?` for shortcut help instead of the removed `!` shell-command shortcut.

### Deprecated

### Removed

- Dead code: unused layout widgets, `StatusBlock`, `input` package, orphan exported helpers, and unused clipboard read-text path.

### Fixed

- `@` file picker: cancel in-flight `fd` searches on each keystroke / close, surface timeouts as actionable hints, and note when the match list is truncated.

### Security

## [0.17.0] - 2026-08-25

### Added

- `phi run --yolo`: skip all permission checks for one headless run (benchmarks / CI).
- `phi run --tools`: limit a headless run to selected built-in tools.
- Hooks: session lifecycle events now include `usage` — token counts of the latest completed assistant turn.
- Hooks: `post_turn` event fires after each completed assistant stream with per-round `usage` (for audit metrics such as cache hit ratio).
- `util/clipboard` reads and writes the system clipboard (text; images via wl-paste/xclip, osascript/pngpaste, or PowerShell).
- Composer image attachments: Ctrl+V clipboard, `@` image files, pending queue, and LLM `Images` on submit.
- `util/image.Load` reads an image file (raw bytes + content-sniffed MIME type; png/jpeg/gif/webp, up to 10 MiB).

### Changed

- System prompt and `agent_spawn` guidance now state the sub-agent concurrency cap (default 4; spawn beyond it fails, no queue).

### Deprecated

### Removed

### Fixed

- Tool errors no longer duplicate the error text in the TUI (Error and Output shown the same message twice).

### Security

## [0.16.0] - 2026-08-22

### Added

- Hooks: `command` UI intents — `status` (footer), `list` (palette page).
- Hooks: session lifecycle events `session_start`, `session_shutdown`, `session_before_switch`.

### Changed

### Deprecated

### Removed

### Fixed

### Security

## [0.15.0] - 2026-08-20

### Added

### Changed

### Deprecated

### Removed

- `agent_list` `status` filter parameter (always returns the full list; each row still includes `status`).

### Fixed

### Security

## [0.14.0] - 2026-08-20

### Added

- Hook event `command`: `plugin.json` entries register TUI slash commands (`/name` runs `run`). stdout may `submit` a user message or `toast`.

### Changed

- `write` creates or overwrites files (no longer create-only). Use `edit` for surgical changes.
- File tools resolve relative paths against the session cwd and print cwd-relative results (`find`/`ls`/`grep`/`read`/`write`/`edit`). Absolute paths are used internally (including rg/fd) and returned only when the file is outside cwd.
- `find` (formerly `glob`) uses `fd` from `~/.phi/bin` (same as `rg`): respects `.gitignore`, early-stops at limit, optional `limit` arg.
- Renamed directory listing tool `list` → `ls`.

### Deprecated

### Removed

- Built-in `fetch` tool (and `permissions.fetch` config). Use MCP if you still need URL fetching.
- `agent_log` tool (parent agents only get `agent_wait` summaries; job logs remain on disk under `~/.phi/jobs/`).

### Fixed

- `phi update` on Windows: stage the download next to the installed binary (same volume) and fall back to copy when rename still cannot cross drives.
- Assistant fenced code blocks drop the box/`-----` chrome; a muted language caption sits above the highlighted code so mouse selection stays copy-clean.

### Security

## [0.13.0] - 2026-08-18

### Added

- TUI hot-reloads the git branch in the path label: switching branches outside the app (another terminal, an editor) refreshes the label automatically.

### Changed

- TUI activity: tool rows keep a 1-cell braille spinner; the footer uses an
  Knight-Rider scan bar so the two don't share the same glyph.
- Tool routing: bash is no longer described as an inspection tool; grep/glob no
  longer nudge `agent_spawn`; `edit.hash` is the 4 hex chars after `#` in
  `@file path#TAG` (leading `#` / full header copy-paste is accepted).
- **Breaking:** hooks are declared in `plugin.json` (one file, many hooks) instead of
  per-directory `hook.json`. Load `~/.phi/hooks/plugin.json` and
  `~/.phi/hooks/<plugin>/plugin.json` (same under the project `.phi/hooks/`).

### Deprecated

### Removed

- Per-hook `hook.json` directories. Use `plugin.json` instead.

### Fixed

### Security

## [0.12.0] - 2026-08-17

### Added

- Changelog gate: PRs must update `CHANGELOG.md` (with skip labels / `[chore]`), released sections are protected, and GitHub Release notes are taken from this file.

### Changed

- Hashline `edit` now requires a whole-file `@file path#TAG` (`hash` field) from `read`/`grep`; after a successful edit, re-read before another `edit` on that path. Per-line hashes are 3 letters (a-z) and no longer use digits.

### Removed

- Remove the redundant `agent_task` tool; compose `agent_spawn` + `agent_wait` instead.

## [0.11.0] - 2026-08-16

Baseline release when this changelog became the source of truth for user-visible changes.
Earlier releases are available from GitHub tags only.

<!-- Released section ended -->

[Unreleased]: https://github.com/pulseaiclub/phi/compare/v0.30.7...HEAD
[0.30.7]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.7
[0.30.6]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.6
[0.30.5]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.5
[0.30.4]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.4
[0.30.3]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.3
[0.30.2]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.2
[0.30.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.1
[0.30.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.30.0
[0.29.9]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.9
[0.29.8]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.8
[0.29.7]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.7
[0.29.6]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.6
[0.29.5]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.5
[0.29.4]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.4
[0.29.3]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.3
[0.29.2]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.2
[0.29.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.1
[0.29.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.29.0
[0.28.9]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.9
[0.28.8]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.8
[0.28.7]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.7
[0.28.6]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.6
[0.28.5]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.5
[0.28.4]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.4
[0.28.3]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.3
[0.28.2]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.2
[0.28.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.1
[0.28.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.28.0
[0.27.6]: https://github.com/pulseaiclub/phi/releases/tag/v0.27.6
[0.27.5]: https://github.com/pulseaiclub/phi/compare/v0.27.4...v0.27.5
[0.27.4]: https://github.com/pulseaiclub/phi/releases/tag/v0.27.4
[0.27.3]: https://github.com/pulseaiclub/phi/releases/tag/v0.27.3
[0.27.2]: https://github.com/pulseaiclub/phi/releases/tag/v0.27.2
[0.27.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.27.1
[0.27.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.27.0
[0.26.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.26.0
[0.25.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.25.1
[0.25.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.25.0
[0.24.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.24.0
[0.23.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.23.0
[0.22.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.22.0
[0.21.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.21.1
[0.21.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.21.0
[0.20.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.20.0
[0.19.2]: https://github.com/pulseaiclub/phi/releases/tag/v0.19.2
[0.19.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.19.1
[0.19.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.19.0
[0.18.1]: https://github.com/pulseaiclub/phi/releases/tag/v0.18.1
[0.18.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.18.0
[0.17.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.17.0
[0.16.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.16.0
[0.15.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.15.0
[0.14.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.14.0
[0.13.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.13.0
[0.12.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.12.0
[0.11.0]: https://github.com/pulseaiclub/phi/releases/tag/v0.11.0
