# Extension Management Guide

Extensions are Lua model providers. Phi loads them in the
same process and can reload or unload them while the session runs. See
[extensions.md](extensions.md) for the API and
[extension-architecture.md](extension-architecture.md) for runtime details.

## Palette

`Ctrl+K → extensions` opens the management submenu:

| Entry | Effect |
| ----- | ------ |
| `list` | Discovery results, live states, and per-extension actions |
| `reload all` | Rescan both extension directories and replace the runner |

Each extension row offers `reload` and `unload`. Discovery errors and load
failures appear as warning rows with their message. A full reload also runs
when the model changes.

States are `active`, `failed`, and `disposed`. An extension whose entry failed
to compile or initialize is listed as `failed`, and the failure is also shown
as a toast at startup (and after `reload all`), so a missing model is explained
instead of silently absent. Extensions discovered but unloaded appear as
`unknown`. A runtime closed by cancellation or a fatal Lua error is reported as
failed rather than active.

Reload builds and initializes a replacement before closing the old runtime. A
syntax or initialization error therefore leaves the old models available.

## Manifest

One directory per extension: `<dir>/<name>/phi.yaml` (or `phi.yml`) plus the
source entry.

| Field | Notes |
| ----- | ----- |
| `name` | Defaults to the directory name |
| `entry` | Required relative `.lua` source path |
| `version` | Optional, informational |
| `description` | Optional, informational |
| `enabled` | Default `true`; `false` skips the entry |

Discovery scans `~/.phi/extensions` then `<cwd>/.phi/extensions`. Project
extensions win on name collisions. Dot-prefixed directories are skipped;
symlinked directories are followed. `PHI_EXTENSIONS=off` disables discovery.
Old `exec`, `args`, and `transport` fields are not supported.

## Install

```bash
phi plugin install alice/proxy   # release archive, git clone fallback
phi plugin list
phi plugin update [proxy]        # [--check] to report without installing
phi plugin remove proxy
```

Installs land in `~/.phi/extensions/<repo>/`. Use **Ctrl+K → extensions →
reload all** or restart Phi. Source-only Git repositories work directly.
Release assets use `{repo}_{version}.tar.gz` and must contain `phi.yaml` plus
the entry source. Native OS/arch archives are not selected.

## Troubleshooting

- **No extension listed:** check `phi.yaml`, `entry`, and `PHI_EXTENSIONS`.
- **Load rejected:** the entry must be a `.lua` file inside the extension
  directory. `phi.yaml` problems show up as discovery warnings.
- **SSE rejected:** check HTTP status and that the response Content-Type is
  `text/event-stream`.
- **Reload failed but the model still works:** the previous runtime was kept.
- **Unknown model after unload:** reload all or restart to load it again.
