<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">轻量、高性能的终端 AI 编程助手。</p>

<p align="center">
  <a href="https://usephiagent.com/"><img alt="文档" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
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
  <sub>15 MB · ~31 ms · sub-agent · 锚点编辑 · 渐进式 MCP · PXB 插件 · 全屏审阅 &amp; 代码选中 · OpenAI / Anthropic / Gemini</sub>
</p>

![phi 欢迎界面](assets/phi.png)

![phi TUI](assets/image.png)

---

### 安装

安装最新发布版本（macOS / Linux）：

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows（PowerShell 5.1+）：

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

从源码构建（Go 1.26.3+，见 `go.mod`）：

```sh
make build          # 生成 ./phi
make install        # 构建并安装到 $GOBIN
```

### 首次运行

打开配置编辑器选择模型——它会创建 `~/.phi` 目录结构并写入 `~/.phi/config.yaml`：

```sh
phi config
```

也可以设置环境变量做一次性运行，然后启动 TUI：

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
phi
```

### 有什么

- **小且快**——约 15 MB 静态二进制，首帧约 31 ms，只依赖系统库（无 Node / Electron / Python）。数据与测量方法见
  [性能记录](https://usephiagent.com/docs/performance/)。
- **极小的工具集**——`read`、`write`、`edit`、`bash`、`grep`、`find`、`ls`。
  MCP server 与 Skills 以 `mcp://`、`skills://` URL 叠加其上，模型的工具列表因此始终很短。见[工具](https://usephiagent.com/docs/tools/)。
- **子代理**——隔离的 `explore` / `review` / `worker` 任务，其记录不会进入父上下文。
- **不会撑爆上下文的 MCP**——配置 100 个 server，在真正调用之前几乎不消耗 schema token。
- **PXB 插件**——Go、Rust、TypeScript 编写的原生二进制。
- **TUI 内审阅**——`/diff` 做 git 审阅并留行内批注，`/code` 查看源码与 Mermaid 并生成 `path:12-18` 引用。

### 文档

完整文档在 **[usephiagent.com](https://usephiagent.com/docs/getting-started/)**。

| 主题 | 页面 |
| --- | --- |
| 安装、选择模型、第一次 agent 循环 | [快速开始](https://usephiagent.com/docs/getting-started/) |
| `config.yaml`、环境变量、目录结构 | [配置](https://usephiagent.com/docs/configuration/) |
| TUI、快捷键、斜杠与 CLI 命令、主题 | [交互模式](https://usephiagent.com/docs/tui/) |
| 会话：列出、恢复、fork、压缩 | [会话](https://usephiagent.com/docs/sessions/) |
| `phi run` 参数与退出码 | [无头模式](https://usephiagent.com/docs/headless/) |
| 内置工具集 | [工具](https://usephiagent.com/docs/tools/) |
| 隔离的 `explore` / `review` / `worker` 任务 | [子代理](https://usephiagent.com/docs/subagents/) |
| 可复用的 `SKILL.md` 流程 | [Skills（技能）](https://usephiagent.com/docs/skills/) |
| PXB 原生二进制（Go / Rust / TypeScript） | [Extensions（扩展）](https://usephiagent.com/docs/extensions/) |
| 通过 `mcp://` URL 使用 MCP server | [MCP](https://usephiagent.com/docs/mcp/) |
| 体积、构建与缓存数据 | [性能记录](https://usephiagent.com/docs/performance/) |

源码结构： [doc/project-layout.md](doc/project-layout.md)。

### 贡献

开发环境、代码风格与提交规范见 [CONTRIBUTING.md](CONTRIBUTING.md)。

### 赞助商

想赞助 phi？联系 <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a>。

---

**加入社区** [Discord](https://discord.gg/UnyHB3tvRk) · [文档](https://usephiagent.com/) · [博客](https://usephiagent.com/blog/)
