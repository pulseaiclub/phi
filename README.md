<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">Lean, high-performance AI coding agent for your terminal.</p>

<p align="center">
  <a href="https://usephiagent.com/"><img alt="Docs" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
  <a href="https://discord.gg/UnyHB3tvRk"><img alt="Discord" src="https://img.shields.io/badge/discord-community-5865F2?style=flat-square&logo=discord&logoColor=white" /></a>
  <a href="https://github.com/pulseaiclub/phi/blob/main/LICENSE"><img src="https://img.shields.io/github/license/pulseaiclub/phi?style=flat&colorA=222222&colorB=58A6FF" alt="License"></a>
  <a href="https://github.com/pulseaiclub/phi/actions"><img src="https://img.shields.io/github/actions/workflow/status/pulseaiclub/phi/ci.yml?style=flat&colorA=222222&colorB=3FB950" alt="CI"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat&colorA=222222&logo=go&logoColor=white" alt="Go"></a>
  <a href="https://github.com/pulseaiclub/phi/releases"><img src="https://img.shields.io/github/v/release/pulseaiclub/phi?style=flat&colorA=222222&colorB=8957E5" alt="Release"></a>
</p>

<p align="center">
  <a href="README.md">English</a> |
  <a href="README.zh-CN.md">简体中文</a> |
  <a href="README.tr.md">Türkçe</a> |
  <a href="README.ru.md">Русский</a> |
  <a href="README.ja.md">日本語</a> |
  <a href="README.ko.md">한국어</a>
</p>

<p align="center">
  <sub>15 MB · ~31 ms · sub-agents · anchored sloppy edits · progressive MCP · PXB extensions · native diff review &amp; code selection · OpenAI / Anthropic / Gemini</sub>
</p>

![phi welcome](assets/phi.png)

![phi TUI](assets/image.png)

---

### Installation

Install the latest release (macOS / Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows (PowerShell 5.1+):

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

Build from source (Go 1.26.3+, see `go.mod`):

```sh
make build          # produces ./phi
make install        # build and install into $GOBIN
```

### First run

Open the config editor to pick a model — it creates the `~/.phi` layout and
writes `~/.phi/config.yaml`:

```sh
phi config
```

Or set env vars for a one-off run, then start the TUI:

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
phi
```

### What's in the box

- **Small and fast** — a ~15 MB static binary, ~31 ms to first frame, system
  libs only (no Node / Electron / Python). Numbers and method:
  [performance log](https://usephiagent.com/docs/performance/).
- **A tiny toolset** — `read`, `write`, `edit`, `bash`, `grep`, `find`, `ls`.
  MCP servers and skills ride on top as `mcp://` and `skills://` URLs, so the
  model's tool list stays short. See [tools](https://usephiagent.com/docs/tools/).
- **Sub-agents** — isolated `explore` / `review` / `worker` jobs whose
  transcripts never enter the parent context.
- **MCP without context death** — configure 100 servers and pay ~0 schema
  tokens until you call one.
- **PXB extensions** — native binaries in Go, Rust, or TypeScript.
- **In-TUI review** — `/diff` for git review with line notes, `/code` for
  source and Mermaid viewing with `path:12-18` references.

### Documentation

Full docs live at **[usephiagent.com](https://usephiagent.com/docs/getting-started/)**.

| Topic | Page |
| --- | --- |
| Install, first model, first loop | [Getting started](https://usephiagent.com/docs/getting-started/) |
| `config.yaml`, env overrides, workspace layout | [Configuration](https://usephiagent.com/docs/configuration/) |
| TUI, shortcuts, slash and CLI commands, themes | [Interactive mode](https://usephiagent.com/docs/tui/) |
| Sessions: list, resume, fork, compact | [Sessions](https://usephiagent.com/docs/sessions/) |
| `phi run` flags and exit codes | [Headless mode](https://usephiagent.com/docs/headless/) |
| The built-in toolset | [Tools](https://usephiagent.com/docs/tools/) |
| Isolated `explore` / `review` / `worker` jobs | [Sub-agents](https://usephiagent.com/docs/subagents/) |
| Reusable `SKILL.md` procedures | [Skills](https://usephiagent.com/docs/skills/) |
| Native PXB binaries (Go / Rust / TypeScript) | [Extensions](https://usephiagent.com/docs/extensions/) |
| MCP servers via `mcp://` URLs | [MCP](https://usephiagent.com/docs/mcp/) |
| Footprint, build, and cache numbers | [Performance log](https://usephiagent.com/docs/performance/) |

Source tree map: [doc/project-layout.md](doc/project-layout.md).

### Contributing

Development setup, code style, and commit conventions live in
[CONTRIBUTING.md](CONTRIBUTING.md).

### Sponsors

Interested in sponsoring phi? Reach out at <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a>.

---

**Join our community** [Discord](https://discord.gg/UnyHB3tvRk) · [Docs](https://usephiagent.com/) · [Blog](https://usephiagent.com/blog/)
