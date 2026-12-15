<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">軽量で高性能な、ターミナル向けAIコーディングエージェント。</p>

<p align="center">
  <a href="https://usephiagent.com/"><img alt="ドキュメント" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
  <a href="https://discord.gg/UnyHB3tvRk"><img alt="Discord" src="https://img.shields.io/badge/discord-community-5865F2?style=flat-square&logo=discord&logoColor=white" /></a>
  <a href="https://github.com/pulseaiclub/phi/blob/main/LICENSE"><img src="https://img.shields.io/github/license/pulseaiclub/phi?style=flat&colorA=222222&colorB=58A6FF" alt="ライセンス"></a>
  <a href="https://github.com/pulseaiclub/phi/actions"><img src="https://img.shields.io/github/actions/workflow/status/pulseaiclub/phi/ci.yml?style=flat&colorA=222222&colorB=3FB950" alt="CI"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat&colorA=222222&logo=go&logoColor=white" alt="Go"></a>
  <a href="https://github.com/pulseaiclub/phi/releases"><img src="https://img.shields.io/github/v/release/pulseaiclub/phi?style=flat&colorA=222222&colorB=8957E5" alt="リリース"></a>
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
  <sub>15 MB · ~31 ms · サブエージェント · アンカー付きスケッチ編集 · プログレッシブMCP · PXB 拡張機能 · ネイティブな差分レビューとコード選択 · OpenAI / Anthropic / Gemini</sub>
</p>

![phi 歓迎画面](assets/phi.png)

![phi TUI](assets/image.png)

---

### インストール

最新リリースをインストール（macOS / Linux）：

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows（PowerShell 5.1+）：

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

ソースからビルド（Go 1.26.3+、`go.mod` 参照）：

```sh
make build          # ./phi を生成
make install        # ビルドして $GOBIN にインストール
```

### 初回起動

設定エディタを開いてモデルを選ぶ（`~/.phi` のレイアウトを作成し、`~/.phi/config.yaml` を書き込む）：

```sh
phi config
```

または、一回限りの実行用に環境変数を設定し、TUI を起動する：

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
phi
```

### 主な特徴

- **小さく速い** — 約 15 MB の静的バイナリ、初回フレームまで約 31 ms、システムライブラリのみ（Node / Electron / Python なし）。数値と測定方法は
  [パフォーマンス記録](https://usephiagent.com/docs/performance/)。
- **小さなツールセット** — `read`、`write`、`edit`、`bash`、`grep`、`find`、`ls`。MCP サーバーとスキルは `mcp://`・`skills://` URL として上に乗るため、モデルのツール一覧は短いまま。詳細は[ツール](https://usephiagent.com/docs/tools/)。
- **サブエージェント** — 隔離された `explore` / `review` / `worker` ジョブ。トランスクリプトは親コンテキストに入らない。
- **コンテキストを壊さない MCP** — 100 サーバーを設定しても、呼び出すまで schema トークンはほぼゼロ。
- **PXB 拡張機能** — Go、Rust、TypeScript で書けるネイティブバイナリ。
- **TUI 内レビュー** — `/diff` で git をレビューして行コメントを残し、`/code` でソースと Mermaid を表示して `path:12-18` 参照を作れる。

### ドキュメント

完全なドキュメントは **[usephiagent.com](https://usephiagent.com/docs/getting-started/)** にあります。

| トピック | ページ |
| --- | --- |
| インストール、モデル選択、最初のエージェントループ | [はじめに](https://usephiagent.com/docs/getting-started/) |
| `config.yaml`、環境変数、ワークスペース構成 | [設定](https://usephiagent.com/docs/configuration/) |
| TUI、ショートカット、スラッシュ／CLI コマンド、テーマ | [インタラクティブモード](https://usephiagent.com/docs/tui/) |
| セッション：一覧、再開、フォーク、圧縮 | [セッション](https://usephiagent.com/docs/sessions/) |
| `phi run` のフラグと終了コード | [ヘッドレスモード](https://usephiagent.com/docs/headless/) |
| 組み込みツールセット | [ツール](https://usephiagent.com/docs/tools/) |
| 隔離された `explore` / `review` / `worker` ジョブ | [サブエージェント](https://usephiagent.com/docs/subagents/) |
| 再利用可能な `SKILL.md` 手順 | [スキル](https://usephiagent.com/docs/skills/) |
| PXB ネイティブバイナリ（Go / Rust / TypeScript） | [拡張機能](https://usephiagent.com/docs/extensions/) |
| `mcp://` URL 経由の MCP サーバー | [MCP](https://usephiagent.com/docs/mcp/) |
| サイズ、ビルド、キャッシュの数値 | [パフォーマンス記録](https://usephiagent.com/docs/performance/) |

ソース構成： [doc/project-layout.md](doc/project-layout.md)。

### コントリビューション

開発環境、コードスタイル、コミット規約は [CONTRIBUTING.md](CONTRIBUTING.md) を参照。

### スポンサー

スポンサーになりたいですか？ <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a> までご連絡ください。

---

**コミュニティに参加** [Discord](https://discord.gg/UnyHB3tvRk) · [ドキュメント](https://usephiagent.com/) · [ブログ](https://usephiagent.com/blog/)
