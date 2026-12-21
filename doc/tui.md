# TUI architecture

Phi’s interactive UI follows a thin-root split: a thin `Editor` root widget, domain handlers that **own their state**, and dumb widgets under `internal/components`. Agent lifecycle lives in `internal/tui/controller`; session→widget projection lives in `internal/tui/transcript`.

## Object aggregation

```
cmd/main.go
  └─ editor.NewEditor(app, bus, ctrl, …)
       ├─ TranscriptPane   snap, list, mapper, subagents, welcome, text selection
       ├─ ComposerPane     chat, @/slash/?/! pickers, palette (input only)
       ├─ FooterChrome     bottom row for extension status and update hints
       ├─ Overlays         ext-confirm, error
       ├─ DiffPane         full-screen git diff review (`/diff`)
       ├─ CodePane         full-screen source viewer (`/code`)
       ├─ DiagramPane      full-screen Mermaid art (`/code` on *.mmd)
       └─ Submitter        submit / cancel / slash / bash → Controller
```

### Aggregation rules

| Owner | Composes (lifecycle) | Aggregates (injected) |
| ----- | -------------------- | --------------------- |
| `Editor` | all panes, `Submitter`, `toast`, `CommandRegistry` | `Bus`, `App`, `vx` |
| `TranscriptPane` | `MessageList`, `Mapper`, `SubagentStore`, `welcome`, `textSel` | `theme`, `spinner` ref from editor |
| `ComposerPane` | `ChatInput`, pickers, `palette` | callbacks `onSubmit`, `onCancel`, `onRedraw` |
| `FooterChrome` | drawing theme | immutable `State` passed to `Draw` |
| `Overlays` | `confirmAskState`, `errorAskState` | `activity` ref, reply callbacks |
| `DiffPane` | review overlay (rows, notes, search) | `cwd`, submit/copy/toast callbacks |
| `CodePane` | source overlay (lines, caret, selection) | `cwd`, add-to-chat/toast callbacks |
| `Submitter` | `BashRunner` | `Controller`, `Bus`, `CommandRegistry`, pane refs |

**Hard rule:** no `*Editor` back-pointers on handlers. Cross-domain work uses injected refs, callbacks, or `Bus.Publish`. Toast feedback uses `ToastMsg` (Editor owns the overlay); do not inject toast callbacks.

---

## Package layout

```text
internal/tui/
├── editor/                 # Editor root: layout, dispatch, branch watch, command bridge
├── controller/             # Engine lifecycle, Bus/Msg, activity
├── transcript/             # Mapper, SubagentStore, TranscriptPane
├── composer/               # ComposerPane, Deps, Input iface, Status readout
├── footer/                 # FooterChrome: bottom row (extension status, update hint)
├── overlays/               # ext-confirm + error panels
├── submit/                 # Submitter, BashRunner
├── commands/               # registry, builtins, SessionCommands, BranchCommands, ExtCommands
└── pathutil/               # short path + git branch labels
```

| Package | Role |
| ------- | ---- |
| `editor` | TUI root `components.Widget`; wires panes; `Draw` drains the bus |
| `controller` | `Controller` runs `agent.Engine`; publishes `Msg` to the bus only |
| `transcript` | Projects `session.Event` → message list; sub-agent rows; copy selection |
| `composer` | Keyboard routing for chat, `/` slash, `?` shortcuts, `@` mention, `!` shell completion, Ctrl+K palette |
| `footer` | Bottom row renderer: extension status and update hint |
| `overlays` | Modal ext-confirm / error panels; replaces composer when active |
| `components/pane` | Full-screen source viewer (`/code`), Mermaid pane and Git diff review (`/diff`) |
| `submit` | User submit path: agent prompt, slash commands, `!bash`, cancel |
| `commands` | Slash/palette registry; session load/new; extension command bridge |
| `pathutil` | Cwd shortening and git branch labels for composer chrome |

Dumb rendering widgets stay in `internal/components/` (chat, input, palette, mention, transcript blocks, …).

---

## Assembly (`cmd/main.go`)

`cmd` owns project/config loading and constructs collaborators **before** the TUI root:

```text
proj.LoadConfig()
vx, theme, cwd
redraw := controller.NewRedrawRelay()
bus    := controller.NewBus(redraw.Fire)
ctrl   := controller.NewController(bus, proj)
modelNames include ctrl.Extensions().ExtensionModels()
ui     := editor.NewEditor(app, bus, ctrl, vx, theme, cwd, model, skillPaths, contextWindow, modelNames)
redraw.Bind(ui.RequestRedraw)
ui.StartUpdateCheck(...)
ui.StartBranchWatch()
app.Run(ui)
```

Inside `NewEditor`, assembly is one straight line — each piece is built after
everything it reads, so nothing is wired after construction:
transcript → `submit.Busy` → registry → command Context (bus only) →
`ComposerPane` → `Overlays` → `Submitter` → `commands.NewBuiltinRegistry`, which
wires the domain handlers (`SessionCommands`, `BranchCommands`, `ExtCommands`,
settings/skills/diff) completely at construction.

Two choices keep that line free of cycles:

- **Run state is a shared cell.** `submit.Busy` (stream / pending turn / local
  bash) is written by the `Submitter` and read by the composer, so the composer
  never holds the `Submitter`.
- **Overlays are routed, not asked.** `Editor.Handle` gives keys and paste to
  full-screen panes and modal overlays before the composer, so the composer has
  no "am I blocked?" or overlay-key hooks. A modal claims the frame and the
  keyboard from a full-screen pane, which closes.

Shell callbacks aggregate in `commands.HostUI` (implemented by `Editor`), composer
callbacks in `BuiltinComposer` and the per-domain composer interfaces; overlay
hooks in `overlays.ShellHooks`. A palette submenu is opened through the
composer's own `PushPalette`, not through `commands.Context`.

`Editor` does **not** call `project.GetDefaultProject` or construct `Controller`.
It does **not** own command side effects — those live in `internal/tui/commands`.

---

## UI goroutine loop

```text
xui event
  └─ Editor.Handle
       ├─ full-screen overlay (DiffPane / CodePane, when active)
       ├─ modal overlay keys and paste → Overlays (when active)
       └─ ComposerPane.Handle (keys, paste, focus)
            ├─ copy keys    → TranscriptPane
            └─ submit       → bus.Publish(SubmitMsg), applied by the next Draw

app frame
  └─ Editor.Draw
       ├─ drainBus()          # apply pending Msg batch on UI thread
       ├─ full-screen overlay (DiffPane / CodePane) + toast
       ├─ layout: list | chat/overlay | footer
       └─ toast overlay (if visible)
```

Both full-screen overlays (`DiffPane`, `CodePane`) are UI-goroutine objects: they
load, handle keys and paint in one place, and their callbacks (add-to-chat, copy,
toast) run inline — no pane state needs a lock.

`RequestRedraw` → `vx.QueueRefresh()`. The bus coalesces high-frequency stream events; one armed wake can cover many publishes until the next `Drain`.

---

## Bus: publish and drain

**Publish** (any goroutine): widgets, `Controller`, background tasks (`StartBranchWatch`, `StartUpdateCheck`), extension commands.

**Drain** (UI goroutine only, at start of `Draw`):

| Phase | Messages | Handler |
| ----- | -------- | ------- |
| Batch pass | `SessionEventMsg`, `JobProgressMsg` | `TranscriptPane` → optional `Sync`; editor refreshes the status slot |
| Per-msg | everything else | `Editor.Update` → domain handler |

### Transport rules

How data crosses the UI/domain boundary — one rule per direction:

1. **UI goroutine → domain: direct calls.** Wiring sites pass method values
   (`e.ctrl.ImageEnabled`, `e.overlays.Cancel`), never anonymous
   forwarding closures. When a callback needs two calls or a signature
   adapter, it becomes a named `Editor` method (`publishToast`,
   `copyToClipboard`) so the wiring reads as a table of collaborators.
2. **Any goroutine → UI: `bus.Publish`.** Engine events, job progress,
   background checks publish `Msg`s; the UI goroutine applies them in `Drain`.
3. **Widgets stay dumb.** `internal/components` take narrow func fields /
   interfaces; they never import domain packages. The binding happens once,
   in `NewEditor`, as method values.
4. **Immutable collaborators go by value.** Single-creation handles
   (`commands.Context`, working directory) are constructor parameters, not
   accessor funcs — a `func() X` implies it can change or is computed.

### Message routing

| `controller.Msg` | Handler |
| ---------------- | ------- |
| `SessionEventMsg`, `JobProgressMsg` | `TranscriptPane` (in `drainBus`) |
| `SubmitMsg`, `CancelStreamMsg` | `Submitter` |
| `OverlayMsg` (ext-confirm / error ask+dismiss) | `Overlays` |
| `FooterMsg` (activity / clear-if / update hint) | `Editor` / `ActivityHandler` |
| `ExtSessionEffectsMsg` | `Editor` (+ toast when set) |
| `MentionResultsMsg`, `BranchLabelMsg` | `ComposerPane` |
| `ToastMsg` | `Editor` toast overlay |
| `ExtCommandResultMsg` | `ExtCommands` |

---

## Interaction flows

### 1. Agent submit

```text
User Enter in composer
  → ComposerPane publishes SubmitMsg{text}
  → drainBus → Submitter.Submit
       ├─ "!cmd" prefix  → BashRunner (local shell, SessionEventMsg for output)
       ├─ "/slash"       → CommandRegistry / SessionCommands / ExtCommands
       └─ plain text     → Controller.Submit → agent.Engine.Loop (background)
                              └─ SessionEventMsg, FooterMsg, OverlayMsg, …
```

`Submitter` clears composer input after slash/bash; agent submit passes pending skills from composer.

The `!` picker uses [sev](https://github.com/pulseaiclub/sev) to complete commands,
subcommands, flags, paths, and Git arguments. It works without previously executed
commands, uses the workspace directory for generators, and shows command descriptions.
The engine is initialized on the first completion request; generators have a 20 ms
budget and run off the UI goroutine. Prefix matches take priority, with fuzzy
matches as a fallback.

Rows contain the whole command line. Accepting one (Tab, or Enter on a row that
differs from what was typed) replaces the text after the bang. Enter runs the
command when the list is empty. Trailing spaces and quoting are preserved when
requesting and inserting completions.

Shell commands no longer read or write `history.jsonl` or its rotated backup.
Completion history ranking is disabled. Existing history files are ignored and
remain excluded from the session picker; ordinary session transcripts are unchanged.
Completion requires no API key or download.

Composer prompt recall is opt-in. With `PHI_PROMPT_HISTORY=on`, the last ten
submitted prompts for the workspace are kept in `prompts.json` in the project's
session directory. Up/Down (or Ctrl+P/Ctrl+N) walk them in the composer; slash and
shell commands are not recorded. The default is off. While it is on, `?` lists
the recall keys.

### 2. Stream and transcript

```text
Controller.runLoop
  → engine.Loop events
  → bus.Publish(SessionEventMsg{Event})
  → drainBus: TranscriptPane.ApplySession
  → TranscriptPane.Sync (mapper + subagent store)
  → Editor updates ActivityHandler and derives the status slot from the snapshot
  → stick-to-bottom if user was pinned
```

`JobProgressMsg` updates nested sub-agent tool rows without full thread resync when the tree is unchanged.

### 3. Cancel

```text
Esc / composer cancel
  → CancelStreamMsg
  → Submitter.Cancel → Controller cancels stream context
  → FooterMsg{Kind: FooterClearIfActivity} when activity was cancelled
```

### 4. Extension confirmation

```text
Extension requests confirmation
  → Controller publishes OverlayMsg (ext-confirm ask)
  → Overlays.Apply → replaces composer bottom panel
  → user keys → Overlays → Controller reply channel
  → OverlayMsg dismiss Kind on timeout/cancel
```

While an overlay is active the editor routes keys, paste, and mouse focus to it,
and a full-screen pane gives up the frame, so the composer never has to ask
whether it is blocked.

### 5. Slash / palette / extensions

```text
/something or Ctrl+K
  → ComposerPane local UI OR SubmitMsg with slash text
  → Submitter.dispatchSlash → CommandRegistry
  → SessionCommands (/new) or builtins
  → ExtCommands (async) → ExtCommandResultMsg → palette push / toast
```

`commands.NewBuiltinRegistry` owns slash/palette registration. Domain handlers
(`SessionCommands`, `SettingsCommands`, `ExtCommands`, …) call `Ctrl` / `Bus` /
`commands.HostUI` (the editor aggregate) / their composer slice directly — no
Editor closures.

`/fork` (`SessionCommands.Fork`) copies the session at its current point: both
sessions keep going from here with the same history. It takes no arguments:
extra words get a usage toast instead of falling through to a prompt, and a
running reply, local bash or open overlay refuses it.

One move, no options: `session.Manager.Fork` writes the current branch to a new
JSONL file (new id, source recorded as `parentSession`, entry ids copied
verbatim) and reopens it through `session.OpenSession`, so the fork is read back
by the same loader as any session. `EngineController.ForkSession` writes that
file before anything else changes, so a failure keeps the source active; then
the engine is rebound and only then does the session lifecycle fire with
`reason: "fork"`. The UI refresh mirrors `/resume` (`afterSessionSwitch`):
extension commands re-register, the transcript is rebuilt from replay (sub-agent
rows dropped), the model label and activity state reset. The source session is
untouched and stays in the picker.

### 5.5 `/loop`

`/loop` repeats a prompt or extension `/command` while the session is idle: at
a fixed interval, or self-paced (the model ends each reply with a `LOOP: DONE`
/ `LOOP: CONTINUE [interval]` control line that stops the loop or picks the
next wake). The state machine and scheduling live in `internal/loop`; the TUI
side is wiring only:

- `commands.LoopCommands` implements `loop.Host` (Wake/Submit/Busy/Toast/Warn/
  Now as direct passes into the composer stack), registers the `/loop` command,
  and validates the target against the registry — builtins and `!shell` are
  refused at start time, so a bad target never becomes a loop that resends it.
- The scheduler arms `time.AfterFunc` timers whose wake publishes
  `controller.LoopTickMsg{Seq}`; `Seq` invalidates ticks armed before the loop
  set changed. A due fire publishes `SubmitMsg` like a user turn, first marking
  the loop pending so `RunStarted`/`RunFinished` can bind `LoopStartedMsg` /
  `LoopFinishedMsg` generations to it — user-initiated runs bind nothing.
- `SessionCommands` calls `StopForSessionSwitch` on `/new`, `/sessions` resume,
  and `/fork`: loops belong to the session that created them. A cancelled run
  (Esc) stops its loop outright.

The `/sessions` overlay follows this wiring: `SessionCommands.Show` lists the
project's sessions and opens the shared `listpicker` through the
constructor-injected composer surface (`sessionComposer`). Enter resumes the
selection; Ctrl+X arms an in-place destructive confirm (Y/Enter deletes, N/Esc
cancels) and the picker refreshes its rows in place via the composer's
`RefreshSessionList`, keeping the filter query. Deleting the current session
resets the engine to a fresh one, since the old JSONL file is gone. The same
store call backs `phi sessions remove`.

### 6. Background chrome

| Source | Msg | Target |
| ------ | --- | ------ |
| `StartBranchWatch` | `BranchLabelMsg` | composer bottom-right label |
| `StartUpdateCheck` | `FooterMsg` (update available) | editor-owned footer state |
| Extension session lifecycle | `ExtSessionEffectsMsg` | editor-owned footer state + toast |

---

## Layering vs `internal/components`

| Layer | Responsibility |
| ----- | -------------- |
| `internal/components/*` | Draw/handle only; no bus, no engine |
| `internal/tui/*` | State, routing, session projection, submit |
| `internal/tui/controller` | Agent engine, jobs, extensions/MCP |
| `cmd` | Config, xui, bus/controller construction, `NewEditor` |

Reference implementation patterns: `internal/tui/editor/editor.go` (assembly; `NewEditor` wires bus/controller/app), `internal/tui/transcript/mapper.go` (transcript projection), `internal/tui/submit/submitter.go` (submit/cancel/bash).
