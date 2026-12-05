<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">軽量で高性能な、ターミナル向けAIコーディングエージェント。</p>

<p align="center">
  <a href="https://pulseaiclub.github.io/"><img alt="ドキュメント" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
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
  <a href="README.ru.md">Русский</a>
</p>

- 15 MB · ~31 ms · サブエージェント · アンカー付きスケッチ編集 · プログレッシブMCP · PXB 拡張機能 · ネイティブな差分レビューとコード選択 · OpenAI / Anthropic / Gemini

![phi 歓迎画面](assets/phi.png)

![phi TUI](assets/image.png)

![phi 差分レビュー](assets/diff.png)

- [スポンサー](#sponsors)
- [ドキュメント](https://pulseaiclub.github.io/docs/getting-started/)
- [クイックスタート](#quick-start)
- [リソース使用量](#footprint)
- [設定](#configuration)
- [インタラクティブモード](#interactive-mode)
- [差分レビュー](#diff-review)
- [コードビューア](#code-viewer)
- [コマンド](#commands)
- [セッション](#sessions)
- [ヘッドレスモード](#headless-mode)
- [Skills](#skills)
- [Extensions](#extensions)
- [MCP](#mcp)
- [ツール](#tools)
- [プロジェクト構成](doc/project-layout.md)

## Sponsors

スポンサーになりたいですか？ <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a> までご連絡ください。

<table>
<tr>
<tr>
<td align="center" width="50%"><a href="https://mozhenzhen.com/go/phi"><img src="assets/sponsor/mozz-en.png" alt="Mozhenzhen" width="100%" /></a></td>
<td valign="top" width="50%">🐼 <strong>パートナーおすすめ: AIに過剰な出費をやめろ！高額API？偽モデル？騙されてない？購入前に <a href="https://mozhenzhen.com/go/phi">Mozhenzhen</a> をチェック：</strong><br/><br/>🏷️ <strong>トークンに過剰支払いにうんざり？[価格チェック]</strong> 2,000以上のモデル · 35万以上のリスト。公式サブスクリプション、APIリレー、従量課金の料金を横並びで比較。<br/>🛡️ <strong>偽モデルや性能低下モデルが心配？[検証]</strong> 5,000以上のAPIリレー · 10万以上のレポート。開発者の実際のレビューを確認し、モデルの正当性を検証。<br/>🧭 <strong>信頼できるアカウントやチャージを探している？[アカウント＆チャージディレクトリ]</strong> 1,200以上の販売者 · 2万以上の商品（アカウント、チャージ、チーム席）で、事前価格、納品速度、保証条件を確認。<br/>🎁 <strong>無料APIクレジットが欲しい？[無料特典]</strong> 毎日更新される無料プラン、プロモーション、コミュニティリレーハブをいつでもゲット。<br/>⭐ <strong>常に無料 · MozhenzhenはAIサービスを販売しない — ランキングは完全にデータドリブン</strong> 👉 今すぐチェック: <a href="https://mozhenzhen.com/go/phi">mozhenzhen.com</a></td>
</tr>
</table>

## Quick start

最新リリースをインストール（macOS / Linux）：

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows（PowerShell 5.1+）：

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

初回起動にはモデルが必要。設定エディタを開く（`~/.phi` のレイアウトを作成し、`~/.phi/config.yaml` を書き込む）：

```sh
phi config
```

または、一回限りの実行用に環境変数を設定する：

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
```

それからTUIを起動する：

```sh
phi
```

またはソースからビルド（Go 1.26.3+、`go.mod` 参照）：

```sh
make build          # produces ./phi
make install        # build and install into $GOBIN
```

初回起動時に、phi は `~/.phi/` の下にこれらのディレクトリを自動的に作成する：

- `bin/` — ダウンロードされた検索ツール（`fd`, `rg`）
- `skills/` — グローバル `SKILL.md` ファイル
- `extensions/` — インストール済み拡張機能（[doc/extensions.md](doc/extensions.md) 参照）
- `session/` — 永続化されたセッション、プロジェクトディレクトリごとに1つのフォルダ
- `jobs/` — サブエージェントのトランスクリプト、ジョブごとに1つのフォルダ

検索ツール（`fd`, `rg`）は、見つからない場合にバックグラウンドで `~/.phi/bin` にダウンロードされる。

TUI はモデルに4つのコアツール — `read`、`write`、`edit`、`bash` — に加えて `grep`、`find`、`ls` を提供する。モデルはこれらを使ってリクエストを完了する。外部HTTPフェッチは、MCPが設定されている場合に利用可能。

## Footprint

シンプルだけでは不十分 — phi は瞬時に感じられ、負荷下でも安く済むように構築されている。phi の数値は、macOS arm64 上のストリップされたリリースビルド（`CGO_ENABLED=0`、`-ldflags="-s -w"`）である。他のハーネスは公開されている Linux PSS / インタラクティブ PTY の数値を使っている。

### Time to first frame

<p align="center">
  <img src="assets/perf-first-frame.png" alt="Time to first frame: phi 0.031s vs other terminal harnesses" width="900">
</p>

### Idle RAM · 1 session

<p align="center">
  <img src="assets/perf-ram-1.png" alt="Idle RAM, 1 session: phi 21.2 MB vs other terminal harnesses" width="900">
</p>

### Idle RAM · 10 sessions

<p align="center">
  <img src="assets/perf-ram-10.png" alt="Idle RAM, 10 sessions: phi 221 MB vs other terminal harnesses" width="900">
</p>

|| Metric | phi |
|| --- | ---: |
|| Release binary | **~15 MB** |
|| Idle RSS (1 session) | **~21 MB** |
|| 10 idle sessions (total RSS) | **~221 MB** |
|| Time to first frame | **~31 ms** (26–49 ms) |
|| Cold `go build` (empty `GOCACHE`) | **~5.5 s** |
|| Warm rebuild | **~0.7 s** |
|| Go source (excl. tests) | **~54k lines** (~49k non-blank) / 345 files |
|| Go packages | **84** |
|| Direct module deps | **8** |
|| Linked runtimes | system libs only (no Node / Electron / Python) |

Timing, memory, and size rows were measured on the macOS arm64 setup above
and have not been re-run since they were first published. The source, package, and
dependency rows were re-measured in November 2026 (2026-11-11) against the main branch:

- Source: non-test `*.go` files tracked by git in the root module (excluding
  `ext/`), counted with `wc -l` (lines) and `grep -cv '^\s*$'` (non-blank lines),
  because `cloc` and `tokei` were not available.
- Packages: directories containing `.go` files in the root module (excluding
  `ext/`, a separate module), equivalent to `go list ./...`.
- Direct deps: non-`// indirect` entries in the `require` blocks of `go.mod`.

## Configuration

phi は `~/.phi/config.yaml`（標準YAML）を読み込む。環境変数は一回限りの実行で上書きする。`phi config` は同じファイルを編集する全画面ターミナルエディタを開く — 保存するまで何も書き込まれず、前のファイルは `config.yaml.bak` として保持される。

```
phi config keys
  ↑↓ ←→      move / cycle a value        a   add a model
  ⏎          edit or open a picker       d   delete the focused row
  esc        close, or quit              f   fetch model ids from the provider
  ^s         save                        s   save        q  quit
```

空のフィールドは「未設定」、つまりローダーが埋める値を意味する。プレースホルダーはその値を表示する。

```yaml
# ~/.phi/config.yaml
models:
  - name: gpt-4o
    api: OpenAI             # OpenAI | OpenAIResponses | Anthropic | Gemini (empty → OpenAI-compatible)
    api_key: sk-...         # or set PHI_API_KEY
    base_url: https://api.openai.com/v1   # default; PHI_BASE_URL overrides
    context_window: 128000  # optional
    default: true           # the model used at startup; first entry wins if absent
  - name: claude-sonnet-4-20250514
    api: Anthropic          # required — no name/URL guessing
    api_key: sk-ant-...
    base_url: https://api.anthropic.com
    context_window: 200000
  - name: deepseek-flash    # built-in preset: base_url / context / thinking filled in
    api_key: sk-...
  - name: gemini-2.5-flash  # built-in preset (api: Gemini)
    api_key: ...
    think_level: high       # optional: off | minimal | low | medium | high | …

skill_path: ~/.phi/skills # where SKILL.md files are loaded from; "~/…" is expanded
theme: dark               # built-in TUI theme: dark (default) | darcula | pink | terminal

agents:
  enabled: true           # default; set false to disable agent_* sub-agent tools
  models:                 # optional per-role defaults; omit → inherit parent model
    explore: cheap-model
    review: strong-model
    worker: coding-model

```

組み込みプリセットと思考ワイヤーフォーマットは [doc/models.md](doc/models.md) を参照。

環境変数による上書き：

|| Variable         | Overrides          |
|| ---------------- | ------------------ |
|| `PHI_API_KEY`    | `models[].api_key` (default model) |
|| `PHI_MODEL`      | fallback model name when no model is configured |
|| `PHI_BASE_URL`   | `models[].base_url` (default model) |
|| `PHI_SKILL_PATH` | `skill_path`       |
|| `PHI_THINK_LEVEL` | `models[].think_level` (default model; `off` disables) |
|| `PHI_PROMPT_HISTORY` | Composer prompt recall (`on` enables; off by default, writes `prompts.json` in the project's session directory) |

プロバイダールーティングは明示的な `api` フィールド（`OpenAI` / `Anthropic` / `Gemini`）を使う。[Supported models](doc/models.md) を参照。

### Workspace layout

```
~/.phi/
├── config.yaml   # global configuration
├── bin/          # downloaded search tools (fd, ripgrep)
├── skills/       # SKILL.md skill directories
├── extensions/   # PXB binaries + phi.yaml
├── jobs/         # sub-agent job artifacts (meta, logs, result.md)
└── session/      # persisted sessions, one dir per working directory
    └── <encoded-cwd>/
```

## Interactive mode

`phi` はTUIを開始する：上部にチャットトランスクリプト、下部にエディタ、アクティビティを表示するフッター。より新しいリリースが利用可能な場合、フッターに `0.2.0 available · phi update` のようなヒントが表示される。

アシスタントの出力はMarkdown（CommonMark/GFM）としてレンダリングされる：見出し、強調、取り消し線、リンク、ブロッククォート、リスト、タスクチェックボックス、テーブルはアクティブなテーマでスタイル付けされる。囲いコードブロックにはマイルドな言語キャプションと言語別の構文ハイライトが付く。構造マーカー（`#`、`` ` ``、`*`）は除去される。

エディタは以下をサポートする：

- `@` — ファジーファルメンション選択器（`@` を入力してパスの入力を開始）
- `/` — スラッシュコマンド選択器（`/sessions`、`/branch`、`/skill`、`/new`、`/fork`、`/compact`、`/diff`、`/code`）
- `?` — ショートカットヘルプ選択子（`/`、`!`、`!!`、`@`、キーバインドを一覧表示；`Esc` で閉じる）
- `!command` — ローカルでシェルコマンドを実行し、出力をトランスクリプトにストリームする（[Commands](#commands) 参照）
- `Ctrl+K` — コマンドパレット：settings → model / theme / agents（ロール別モデルを含む）/ thinking / debug、拡張機能管理（`extensions`）；`/skill` でスキルを選択。

### Keyboard shortcuts

|| Key            | Action                          |
|| -------------- | ------------------------------- |
|| `Ctrl+C`       | Quit phi                        |
|| `Esc`          | Cancel the running agent / close pickers |
|| `Ctrl+K`       | Toggle the command palette      |
|| `Ctrl+A`       | Jump to the start of the line   |
|| `Ctrl+E`       | Jump to the end of the line     |
|| `Ctrl+U`       | Clear the composer input, images, and skills |
|| `Ctrl+V`       | Paste text, or attach an image from the clipboard |
|| `Shift+Enter`  | Insert a newline in the composer |
|| `Ctrl+Shift+C` | Copy the selected transcript text |

テーマ：`Dark`（デフォルト）、`Darcula`、`Pink`、`Terminal`。起動テーマは `~/.phi/config.yaml` 内の `theme:` キー（`phi config` のAppearance）で制御される。設定 → テーマのパレットでライブに切り替え、`Ctrl+S` でハイライトされたテーマを起動テーマとして保存する。

## Diff review

`/diff` はTUI内のフル画面gitレビュー — 変更を読み、行レベルのメモを残し、ターミナルを離れることなくエージェントに渡す。

|| Command | What opens |
|| --- | --- |
|| `/diff` | Working tree (`git diff`) |
|| `/diff staged` | Staged changes |
|| `/diff HEAD` | Last commit (`git show`) |
|| `/diff @path` | Only that file — `@` comes from file completion, the `--` separator is added for you |
|| `/diff staged @a.go @b.go` | Staged changes in two files |
|| `/diff HEAD @path` | That file against `HEAD` |
|| `/diff main..feat @path` | That file across a range |

`/diff -- <argv>` はdiffの代わりに指定されたgitコマンドを実行する — 例えば `/diff -- git show HEAD~1`。

スラッシュ選択子のEnterは、コンポーザーに `/diff` とスペースを挿入する；送信して開く。オーバーレイ内では：`s` で左右比較、`i` でメモの追加/編集、`x` で削除、`a` でメモをエージェントに送信、`?` でヘルプ、`q` / `Esc` で閉じる。メモはオーバーレイのメモリにのみ存在 — diffを切り替えると捨てられ、ディスクには何も書き込まれない。

## Code viewer

`/code <path>[:line]` はフル画面のソースビューアを開く：構文ハイライト、CJK対応のカーソル（`j`/`k`、`h`/`l`、`gg`/`G`）、インライン検索（`/`、その後 `n`/`N`）、`:line` で行にジャンプ、`v` で行または `p` でカーソル下の段落を選択し、`a` で選択を `path:12-18` の参照としてチャット入力に渡す（モデルが読み取る）。ペインはファイルを自分で読み、機密パス（`~/.ssh`、`.env` など）、バイナリ、8 MiBを超えるファイルをトーストで拒否する。

`Esc` で閉じるか、`/` が押された場所に検索をキャンセルして戻る。ステータス行は読み込み中にパス、カーソル、行数を表示し、`v` アクティブ時に選択サイズを、検索中にマッチカウンター（`2/5`）を表示する。

## Branch switching

`/branch` は2列のブランチ選択子を開く：ブランチ名と直近のコミット。`●` はHEADがいるブランチをマークする。行は現在のブランチ、最近使用されたもの（reflog）、その他のローカルブランチ、リモートトラッキングブランチの順に並ぶ。`Enter` でUIをフリーズせずに切り替える。リモート行はトラッキングするローカルブランチをチェックアウトする。`Ctrl+X` で確認後、マージされていようとされまいと選択されたローカルブランチを削除し、リストを更新する。現在のブランチと他のworktreeで使用中のブランチは拒否される。`/branch <name>` は直接切り替えるか、名前が新しい場合はHEADから作成する。

未コミットの作業は失われることはない：gitが拒否し理由を示す。リプライまたはコマンドの実行中、または未完了のmerge、rebase、cherry-pick、revert、bisect中は切り替えがブロックされる。

## Commands

|| Command            | Description                                   |
|| ------------------ | --------------------------------------------- |
|| `phi`              | Start the interactive TUI                     |
|| `phi run -p "…"`   | Run one agent loop headlessly (see below)     |
|| `phi update`       | Download and install the latest GitHub release |
|| `phi update --check` | Query the latest release without installing |
|| `phi sessions`     | List persisted sessions for this directory    |
|| `phi sessions fork <id>` | Copy a session at its current point, print the new id |
|| `phi sessions remove <id>` | Delete a persisted session for this directory (alias `rm`; unique id prefix ok) |
|| `phi mcp …`        | Manage MCP servers (list, add, remove, call, doctor) — see [MCP](#mcp) |
|| `phi plugin …`     | Manage extensions (install, list, update, remove) — see [Extensions](#extensions) |
|| `phi config`       | Edit the meta config in a terminal UI — see [Configuration](#configuration) |
|| `/sessions`        | List sessions for this directory (TUI)        |
|| `/branch`          | Switch the working branch — see [Branch switching](#branch-switching) |
|| `/new`             | Start a fresh empty session (TUI)             |
|| `/fork`            | Copy this session at its current point into a new one (TUI) |
|| `/compact`         | Compact this session's context now instead of waiting for the threshold (TUI) |
|| `/diff`            | Full-screen git review — see [Diff review](#diff-review) |
|| `/code`            | Full-screen source viewer — see [Code viewer](#code-viewer) |
|| `!command`         | Run a shell command locally, stream output into the transcript; `Esc` cancels it |
|| `!!command`        | Same as `!command`, and also adds the output to the model context |

TUIでは、`!command` は `bash -c` を通じてローカルで実行され — エージェントループの外側で。エージェントのビジー状態にはカウントされず、実行中のコマンドは `Esc` でキャンセルでき、進行中のエージェントターンに影響を与えない。

## Sessions

セッションはワーキングディレクトリごとに `~/.phi/session/<encoded-cwd>/` の下にJSONLトレジャクトリとして自動的に永続化される。

- `phi sessions` — 現在のディレクトリのセッションID、mtime、プレビューを一覧表示
- TUI内の `/sessions` — 同様の操作をアプリ内で実行
- `/new` — 新しいセッションを開始（新しいID、空のトランスクリプト）
- `/fork` — 現在のポイントで現在のセッションを新しいセッションにコピー（新しいID、同じ会話）して切り替える。ソースはそのまま変化なく実行され続ける
- `/compact` — 自動閾値を待つ代わりに今すぐコンテキストを圧縮。結果（圧縮済み、圧縮対象なし、失敗）はトーストとして届く。`Esc` で実行をキャンセル
- `phi sessions remove <id>` — セッションを削除（`rm` も同様に動作。一意のIDプレフィックスで十分）
- `phi sessions fork <id>` — 現在のポイントでセッションをコピーし、新しいIDを出力。`phi run --session <new-id>` でヘッドレスで継続
- `phi run --session <id>` / `phi run --continue-last` — ヘッドレスで復元

## Headless mode

```sh
phi run -p "fix the failing test in internal/tools"
```

TUIなしで1つのエージェントループを実行する。人間が読めるログはstderrに出力。`--jsonl` を付けると、機械が読めるイベントがstdoutに1行ずつJSONオブジェクトとして出力される。

フラグ：

|| Flag                 | Description                                    |
|| -------------------- | ---------------------------------------------- |
|| `-p, --prompt STRING`| Prompt to run (required)                       |
|| `--jsonl`            | Emit JSONL events to stdout                    |
|| `--timeout DURATION` | Limit the agent run wall-clock time (e.g. `10m`; disabled by default) |
|| `--session ID`       | Resume a persisted session by id or unique prefix |
|| `--continue-last`    | Resume the newest persisted session for this directory |
|| `--session-dir DIR`  | Override the session storage directory         |
|| `--tools LIST`       | Enable only these comma-separated built-in tools |
|| `--model NAME`       | Use a configured named model for this run |

`--tools` は `read,ls,grep` のような組み込みツール名を受け入れる。MCPとエージェントツールは設定されている場合に引き続き追加される。このフラグは組み込みツールセットのみをスコープする。

`phi run` のモデル優先順位は `--model` > 構成モデル > `PHI_MODEL`。未知の `--model` 名はループ開始前に失敗し、終了コード3で終了する。

終了コード：`0` 成功 · `1` ランタイム/LLMエラー · `3` 構成/使用法エラー。

## Skills

スキルはYAMLフロントマターとMarkdownボディを含む `SKILL.md` ファイルを持つディレクトリである。`~/.phi/skills/`（または `skill_path` / `PHI_SKILL_PATH`）からロードされ、エージェントのコンテキストに注入されることで、モデルに再利用可能な手順を提供できる：

Agent Skills のロケーション `~/.agents/skills/` と `.agents/skills/` も読み込まれるため、他エージェント用にインストールされたスキルパックは設定なしで動作する。プロジェクトの `.agents/skills/` ディレクトリは、作業ディレクトリから上に向かって検索され、gitリポジトリのルートに到達したらそこで停止する。ルートは順番に検索される — `skill_path` が最初、次に `~/.agents/skills`、その後プロジェクトディレクトリ — 同じスキル名を2つが定義した場合、最初のルートが勝利する。`skill_path` または `PHI_SKILL_PATH` の先頭の `~` はホームディレクトリに展開される。

スキルカタログと `/skill` 選択は、`skills://My%20Skill` のようなURLをエージェントに提供する。`read` はそのURLで `SKILL.md` を開き、URLの後に相対パスを付けるとスキルディレクトリ内のファイルを読み込む。例：`skills://My%20Skill/scripts/check.sh`。シェルコマンドでは、URLではなく `read` が表示するファイルシステムパスを使う。

> **セキュリティ：** スキルファイルはワークスペースのコンテンツであり、信頼できる入力ではない — プロジェクトの `.agents/skills/` は確認なしに読み込まれる。チェックアウトを信頼する前に、`AGENTS.md` をレビューするのと同じようにスキルファイルをレビューすること。

```markdown
---
name: My Skill
 description: What this skill does
license: MIT
compatibility: claude, openai
disable-model-invocation: false
---
Instructions the agent should follow when this skill is relevant.
```

`disable-model-invocation: true` はスキルをシステムプロンプトカタログの外に保持する — 明示的なリクエスト時のみ必要なものに最適。`/skill` リストに残り、そこで選択した場合に引き続き適用される。大文字小文字を区別しない `true` のみが真と見なされ、それ以外の値はすべて `false`。これはカタログフィルタであり、アクセス制御ではない：モデルは依然として `ls` / `find` でファイルを見つけることができる。

TUIでは、`/skill` を入力し、リストから行を選択し、選択したスキルが適用された状態でメッセージを送信する。

## Extensions

拡張機能はstdin/stdoutを介いて**PXB**バイナリプロトコルで通信するネイティブバイナリである（作者SDK：Go `github.com/pulseaiclub/phi/ext/go/phi`、Rust [`ext/rust`](ext/rust) `phi-ext`、TypeScript [`ext/ts`](ext/ts) `@pulseaiclub/phi-ext`）。ツール/セッションイベントにサブスクライブし、LLMツールを登録し、スラッシュコマンドを追加する。

```bash
go get github.com/pulseaiclub/phi/ext/go@v0.25.6
```

```go
package main

import (
	"github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/ext/go/phi"
)

func main() {
	m := phi.New("hello", "0.1.0")
	m.OnToolCall(func(ev ext.ToolCallEvent) *ext.ToolCallResult {
		// return &ext.ToolCallResult{Block: true, Reason: "..."}
		return nil
	})
	_ = m.Run()
}
```

`~/.phi/extensions/<name>/` の下に `phi.yaml` でバイナリを指すようにインストールする。TUIでは：`Ctrl+K` → **extensions**。`PHI_EXTENSIONS=off` で無効化。完全ガイド：[doc/extensions.md](doc/extensions.md)。

Apple Siliconでのコーデックスループット（リリース版、シングルスレッド）：

|| Implementation | Hello encode+decode | Frame write+read (in-memory) | Allocs |
||---|---|---|---|
|| Rust PXB (`phi-ext`) | ~0.12 µs | ~0.06 µs | — |
|| Go PXB (`ext/go/pxb`) | ~0.11 µs | ~0.05 µs | 3 / op |
|| Go JSON lines | ~1.2 µs | — | 15 / op |

JSON linesに対する約10倍の差はプロトコル（固定ヘッダー + タグ付きフィールド）によるものであり、言語によるものではない — RustとGoは同じコーデック作業でノイズ内。実際の拡張機能レイテンシは、プロセスのspawnとパイプRTTが支配的。リプローブ：`ext/rust` で `cargo run --release --example bench`。

## MCP

**100個のMCPサーバーを設定。呼び出すまで約0スキーマトークン。**

ほとんどのMCPホストは、質問する前にすべての `tools/list` スキーマをモデルコンテキストにダンプする — ブラウザスタックだけで5万以上のトークンを消費する。phiはそうしない。

代わりにMCPは通常のツール上の**URL名前空間**であり、システムプロンプトには設定された**サーバー名**（スキーマなし）が一覧表示される：

|| Action | Call |
|| --- | --- |
|| List tools on a server | `ls mcp://<server>/tools/` |
|| Fetch a slim parameter summary | `read mcp://<server>/tools/<tool>` |
|| Invoke | `write mcp://<server>/tools/<tool>` with content = JSON args |

フロー：プロンプトからサーバーを選択 → `ls` → `read` → `write`。サブプロセスは初回使用時に**レイジー**に起動する。ブラウズで利用可能なツールを一覧表示。呼び出しで選択したMCPツールを実行し、結果を返す。

```sh
phi mcp add browsermcp -- npx @browsermcp/mcp@latest
phi mcp doctor
# In the TUI, the model can use configured servers without guessing MCP exists
```

構成：`~/.phi/mcp.json`（プロジェクト `<cwd>/.phi/mcp.json` が名前で上書き）。`PHI_MCP=off` で無効化。v1でstdioとHTTPをサポート。

完全ガイド：[doc/mcp.md](doc/mcp.md)。

## Sub-agents

サブエージェントツール（`agent_spawn`、`agent_wait` など）は**デフォルトでオン**。セッションをスリムに保つには、`~/.phi/config.yaml` で無効にする：

```yaml
agents:
  enabled: false
```

または、パレットから現在のセッションで切り替える：settings → agents。無効化すると、これらのツールは登録されず、モデルはジョブをスポーンできない。

ロール別モデルのデフォルト（オプション）は `agents.models` の下にあり、スポーン時に各ロールがどの構成済みモデル名を使うかを指定する。省略されたロールは親セッションモデルを継承する。現在のセッションのみ一時的に切り替える：settings → agents → models → explore|review|worker（settings → modelでEnterするのと同じセッション固有のセマンティクス；`config.yaml` に書き込まない）。モデルピッカーでCtrl+S、その後Y/Enterでハイライトされたモデルをグローバルデフォルトとして保存する。

サブエージェント自体は**ロール**（`explore` デフォルト | `review` | `worker`）を使う：

|| Role | Tools | Use for |
||------|--------|---------|
|| `explore` | no write/edit; bash except hard denies | Multi-hop recon / map structure |
|| `review` | same as explore | Diffs / checks; report only |
|| `worker` | full tools except nesting; bash except hard denies | Scoped, self-contained edits |

デフォルトはexplore（編集不可）。スコープ化された変更を隔離されたコンテキストで実装する場合はworkerを優先する。

## Tools

モデルが呼び出せる組み込みツール（`internal/tools/` 参照）：

|| Tool           | Purpose                                      |
|| -------------- | -------------------------------------------- |
|| `bash`         | Run a shell command in the working directory |
|| `read`         | Read a file                                  |
|| `write`        | Write a file                                 |
|| `edit`         | Targeted edit of a file                      |
|| `grep`         | Regex search across files                    |
|| `find`         | File patterns (fd)                           |
|| `ls`           | Directory listing                            |
|| `agent_spawn`  | Start an isolated sub-agent job (async)      |
|| `agent_wait`   | Wait for a job; returns short summary only   |

サブエージェントのトランスクリプトは `~/.phi/jobs/<id>/` の下に存在し、親コンテキストに**注入されない** — wait/taskのサマリーのみ注入される。

高速検索ツール（`fd`, `ripgrep`）は、初回起動時に見つからない場合に `~/.phi/bin` にダウンロードされる。

ソースツリーマップは [Project layout](doc/project-layout.md) を参照。

開発環境の設定、コードスタイル、コミット規約は [CONTRIBUTING.md](CONTRIBUTING.md) を参照。
