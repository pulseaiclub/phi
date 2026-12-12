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
  <a href="README.ru.md">Русский</a> |
  <a href="README.ja.md">日本語</a> |
  <a href="README.ko.md">한국어</a>
</p>

- 15 MB · ~31 ms · サブエージェント · アンカー付きスケッチ編集 · プログレッシブMCP · PXB 拡張機能 · ネイティブな差分レビューとコード選択 · OpenAI / Anthropic / Gemini

![phi 歓迎画面](assets/phi.png)

![phi TUI](assets/image.png)

- [スポンサー](#スポンサー)
- [ドキュメント](https://pulseaiclub.github.io/docs/getting-started/)
- [クイックスタート](#クイックスタート)
- [リソース使用量](#リソース使用量)
- [設定](#設定)
- [インタラクティブモード](#インタラクティブモード)
- [差分レビュー](#差分レビュー)
- [コードビューア](#コードビューア)
- [コマンド](#コマンド)
- [セッション](#セッション)
- [ヘッドレスモード](#ヘッドレスモード)
- [スキル](#スキル)
- [Shots（定型プロンプト）](#shots定型プロンプト)
- [拡張機能](#拡張機能)
- [MCP](#mcp)
- [ツール](#ツール)
- [プロジェクト構成](doc/project-layout.md)

## スポンサー

スポンサーになりたいですか？ <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a> までご連絡ください。

<table>
<tr>
<tr>
<td align="center" width="50%"><a href="https://mozhenzhen.com/go/phi"><img src="assets/sponsor/mozz-en.png" alt="Mozhenzhen" width="100%" /></a></td>
<td valign="top" width="50%">🐼 <strong>パートナーおすすめ: AIに過剰な出費をやめろ！高額API？偽モデル？騙されてない？購入前に <a href="https://mozhenzhen.com/go/phi">Mozhenzhen</a> をチェック：</strong><br/><br/>🏷️ <strong>トークンに過剰支払いにうんざり？[価格チェック]</strong> 2,000以上のモデル · 35万以上のリスト。公式サブスクリプション、APIリレー、従量課金の料金を横並びで比較。<br/>🛡️ <strong>偽モデルや性能低下モデルが心配？[検証]</strong> 5,000以上のAPIリレー · 10万以上のレポート。開発者の実際のレビューを確認し、モデルの正当性を検証。<br/>🧭 <strong>信頼できるアカウントやチャージを探している？[アカウント＆チャージディレクトリ]</strong> 1,200以上の販売者 · 2万以上の商品（アカウント、チャージ、チーム席）で、事前価格、納品速度、保証条件を確認。<br/>🎁 <strong>無料APIクレジットが欲しい？[無料特典]</strong> 毎日更新される無料プラン、プロモーション、コミュニティリレーハブをいつでもゲット。<br/>⭐ <strong>常に無料 · MozhenzhenはAIサービスを販売しない — ランキングは完全にデータドリブン</strong> 👉 今すぐチェック: <a href="https://mozhenzhen.com/go/phi">mozhenzhen.com</a></td>
</tr>
</table>

## クイックスタート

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
make build          # ./phi を生成
make install        # ビルドして $GOBIN にインストール
```

初回起動時に、phi は `~/.phi/` の下にこれらのディレクトリを自動的に作成する：

- `bin/` — ダウンロードされた検索ツール（`fd`, `rg`）
- `skills/` — グローバル `SKILL.md` ファイル
- `extensions/` — インストール済み拡張機能（[doc/extensions.md](doc/extensions.md) 参照）
- `session/` — 永続化されたセッション、プロジェクトディレクトリごとに1つのフォルダ
- `jobs/` — サブエージェントのトランスクリプト、ジョブごとに1つのフォルダ

検索ツール（`fd`, `rg`）は、見つからない場合にバックグラウンドで `~/.phi/bin` にダウンロードされる。

TUI はモデルに4つのコアツール — `read`、`write`、`edit`、`bash` — に加えて `grep`、`find`、`ls` を提供する。モデルはこれらを使ってリクエストを完了する。外部HTTPフェッチは、MCPが設定されている場合に利用可能。

## リソース使用量

シンプルだけでは不十分 — phi は瞬時に感じられ、負荷下でも安く済むように構築されている。phi の数値は、macOS arm64 上のストリップされたリリースビルド（`CGO_ENABLED=0`、`-ldflags="-s -w"`）である。他のハーネスは公開されている Linux PSS / インタラクティブ PTY の数値を使っている。

### 初回フレームまでの時間

<p align="center">
  <img src="assets/perf-first-frame.png" alt="初回フレームまでの時間: phi 0.031s 対 他のターミナルハーネス" width="900">
</p>

### アイドル時メモリ · 1 セッション

<p align="center">
  <img src="assets/perf-ram-1.png" alt="アイドル時メモリ（1 セッション）: phi 21.2 MB 対 他のターミナルハーネス" width="900">
</p>

### アイドル時メモリ · 10 セッション

<p align="center">
  <img src="assets/perf-ram-10.png" alt="アイドル時メモリ（10 セッション）: phi 221 MB 対 他のターミナルハーネス" width="900">
</p>

| 指標 | phi |
| --- | ---: |
| リリースバイナリ | **~15 MB** |
| アイドルRSS（1 セッション） | **~21 MB** |
| 10 個のアイドルセッション（RSS 合計） | **~221 MB** |
| 初回フレームまでの時間 | **~31 ms**（26–49 ms） |
| コールド `go build`（空の `GOCACHE`） | **~5.5 s** |
| ウォームリビルド | **~0.7 s** |
| Go ソース（テストを除く） | **~54k 行**（空行を除き ~49k 行）/ 345 ファイル |
| Go パッケージ数 | **84** |
| 直接モジュール依存 | **8** |
| リンクされるランタイム | システムライブラリのみ（Node / Electron / Python なし） |

タイミング、メモリ、サイズの行は上記の macOS arm64 環境で測定され、初回公開以降は再測定していない。ソース、パッケージ、依存の行は 2026 年 11 月（2026-11-11）に main ブランチに対して再測定した：

- ソース：ルートモジュールで git が追跡する非テストの `*.go` ファイル（`ext/` を除く）。`cloc` と `tokei` が使えなかったため、`wc -l`（行数）と `grep -cv '^\s*$'`（空行以外の行数）で数えた。
- パッケージ：ルートモジュールで `.go` ファイルを含むディレクトリ（`ext/` は別モジュールなので除く）。`go list ./...` と等価。
- 直接依存：`go.mod` の `require` ブロックのうち `// indirect` でないエントリ。

## 設定

phi は `~/.phi/config.yaml`（標準YAML）を読み込む。環境変数は一回限りの実行で上書きする。`phi config` は同じファイルを編集する全画面ターミナルエディタを開く — 保存するまで何も書き込まれず、前のファイルは `config.yaml.bak` として保持される。

```
phi config のキー操作
  ↑↓ ←→      移動 / 値を切り替え          a   モデルを追加
  ⏎          編集、またはピッカーを開く   d   フォーカス中の行を削除
  esc        閉じる、または終了            f   プロバイダーからモデルIDを取得
  ^s         保存                          s   保存        q  終了
```

空のフィールドは「未設定」、つまりローダーが埋める値を意味する。プレースホルダーはその値を表示する。

```yaml
# ~/.phi/config.yaml
models:
  - name: gpt-4o
    api: OpenAI             # OpenAI | OpenAIResponses | Anthropic | Gemini（空なら OpenAI 互換）
    api_key: sk-...         # または PHI_API_KEY を設定
    base_url: https://api.openai.com/v1   # デフォルト；PHI_BASE_URL が上書き
    context_window: 128000  # 任意
    default: true           # 起動時に使うモデル；省略時は最初のエントリ
  - name: claude-sonnet-4-20250514
    api: Anthropic          # 必須 — 名前やURLからの推測はしない
    api_key: sk-ant-...
    base_url: https://api.anthropic.com
    context_window: 200000
  - name: deepseek-flash    # 組み込みプリセット：base_url / context / thinking を補完
    api_key: sk-...
  - name: gemini-2.5-flash  # 組み込みプリセット（api: Gemini）
    api_key: ...
    think_level: high       # 任意：off | minimal | low | medium | high | …

skill_path: ~/.phi/skills # SKILL.md を読み込むディレクトリ；"~/…" は展開される
theme: dark               # 組み込み TUI テーマ：dark（デフォルト）| darcula | pink | terminal

agents:
  enabled: true           # デフォルト；false にすると agent_* サブエージェントツールを無効化
  models:                 # 任意のロール別デフォルト；省略時は親モデルを継承
    explore: cheap-model
    review: strong-model
    worker: coding-model

```

組み込みプリセットと思考ワイヤーフォーマットは [doc/models.md](doc/models.md) を参照。

環境変数による上書き：

| 変数 | 上書き対象 |
| ---------------- | ------------------ |
| `PHI_API_KEY` | `models[].api_key`（デフォルトモデル） |
| `PHI_MODEL` | モデルが未設定のときに使うフォールバックのモデル名 |
| `PHI_BASE_URL` | `models[].base_url`（デフォルトモデル） |
| `PHI_SKILL_PATH` | `skill_path` |
| `PHI_THINK_LEVEL` | `models[].think_level`（デフォルトモデル；`off` で無効化） |
| `PHI_PROMPT_HISTORY` | コンポーザーのプロンプト呼び出し履歴（`on` で有効化；デフォルトはオフ、有効時はプロジェクトのセッションディレクトリに `prompts.json` を書き込む） |

プロバイダーのルーティングは明示的な `api` フィールド（`OpenAI` / `Anthropic` / `Gemini`）を使う。[対応モデル](doc/models.md) を参照。

### ワークスペース構成

```
~/.phi/
├── config.yaml   # グローバル設定
├── bin/          # ダウンロードされた検索ツール（fd, ripgrep）
├── skills/       # SKILL.md スキルディレクトリ
├── extensions/   # PXB バイナリ + phi.yaml
├── jobs/         # サブエージェントのジョブ成果物（meta, logs, result.md）
└── session/      # 永続化されたセッション、作業ディレクトリごとに1ディレクトリ
    └── <encoded-cwd>/
```

## インタラクティブモード

`phi` はTUIを開始する：上部にチャットトランスクリプト、下部にエディタ、アクティビティを表示するフッター。より新しいリリースが利用可能な場合、フッターに `0.2.0 available · phi update` のようなヒントが表示される。

アシスタントの出力はMarkdown（CommonMark/GFM）としてレンダリングされる：見出し、強調、取り消し線、リンク、ブロッククォート、リスト、タスクチェックボックス、テーブルはアクティブなテーマでスタイル付けされる。囲いコードブロックにはマイルドな言語キャプションと言語別の構文ハイライトが付く。構造マーカー（`#`、`` ` ``、`*`）は除去される。

エディタは以下をサポートする：

- `@` — ファジーファイルメンション選択器（`@` を入力してパスの入力を開始）
- `/` — スラッシュコマンド選択器（`/sessions`、`/branch`、`/skill`、`/shot`、`/new`、`/fork`、`/compact`、`/diff`、`/code`）
- `?` — ショートカットヘルプ選択子（`/`、`!`、`!!`、`@`、キーバインドを一覧表示；`Esc` で閉じる）
- `!command` — ローカルでシェルコマンドを実行し、出力をトランスクリプトにストリームする（[コマンド](#コマンド) 参照）
- `Ctrl+K` — コマンドパレット：settings → model / theme / agents（ロール別モデルを含む）/ thinking / debug、拡張機能管理（`extensions`）；`/skill` でスキルを選択。

### キーボードショートカット

| キー | 動作 |
| -------------- | ------------------------------- |
| `Ctrl+C` | phi を終了 |
| `Esc` | 実行中のエージェントをキャンセル / ピッカーを閉じる |
| `Ctrl+K` | コマンドパレットの開閉 |
| `Ctrl+A` | 行頭へ移動 |
| `Ctrl+E` | 行末へ移動 |
| `Ctrl+U` | コンポーザーの入力・画像・スキルをクリア |
| `Ctrl+V` | テキストを貼り付け、またはクリップボードの画像を添付 |
| `Shift+Enter` | コンポーザーに改行を挿入 |
| `Ctrl+Shift+C` | 選択したトランスクリプトのテキストをコピー |

テーマ：`Dark`（デフォルト）、`Darcula`、`Pink`、`Terminal`。起動テーマは `~/.phi/config.yaml` 内の `theme:` キー（`phi config` のAppearance）で制御される。設定 → テーマのパレットでライブに切り替え、`Ctrl+S` でハイライトされたテーマを起動テーマとして保存する。

## 差分レビュー

`/diff` はTUI内のフル画面gitレビュー — 変更を読み、行レベルのメモを残し、ターミナルを離れることなくエージェントに渡す。

| コマンド | 開く内容 |
| --- | --- |
| `/diff` | 作業ツリー（`git diff`） |
| `/diff staged` | ステージ済みの変更 |
| `/diff HEAD` | 最新のコミット（`git show`） |
| `/diff @path` | そのファイルのみ — `@` はファイル補完から、`--` 区切りは自動で付く |
| `/diff staged @a.go @b.go` | 2つのファイルのステージ済み変更 |
| `/diff HEAD @path` | そのファイルと `HEAD` の比較 |
| `/diff main..feat @path` | そのファイルの範囲間の変更 |

`/diff -- <argv>` はdiffの代わりに指定されたgitコマンドを実行する — 例えば `/diff -- git show HEAD~1`。

スラッシュ選択子のEnterは、コンポーザーに `/diff` とスペースを挿入する；送信して開く。オーバーレイ内では：`s` で左右比較、`i` でメモの追加/編集、`x` で削除、`a` でメモをエージェントに送信、`?` でヘルプ、`q` / `Esc` で閉じる。メモはオーバーレイのメモリにのみ存在 — diffを切り替えると捨てられ、ディスクには何も書き込まれない。

## コードビューア

`/code <path>[:line]` はフル画面のソースビューアを開く：構文ハイライト、CJK対応のカーソル（`j`/`k`、`h`/`l`、`gg`/`G`、単語移動 `w`/`W`/`b`/`B`）、インライン検索（`/`、その後 `n`/`N`）、`:line` で行にジャンプ、`v` で行または `p` でカーソル下の段落を選択し、`a` で選択を `path:12-18` の参照としてチャット入力に渡す（モデルが読み取る）。ペインはファイルを自分で読み、機密パス（`~/.ssh`、`.env` など）、バイナリ、8 MiBを超えるファイルをトーストで拒否する。

Mermaidソース（`*.mmd`、`*.mermaid`、`*.flow`）はテキストではなく図として表示される。ペインはターミナルに合わせた全画面のUnicodeアートに描画し、テーマの色で彩色する。`s` で図とMermaidソースを切り替え、`c` でソースをコピーし、`h`/`l` でターミナルより幅の広い図をパンできる。読み込みや描画に失敗した場合は閉じずに理由を表示する。

`Esc` で閉じるか、`/` が押された場所に検索をキャンセルして戻る。ステータス行は読み込み中にパス、カーソル、行数を表示し、`v` アクティブ時に選択サイズを、検索中にマッチカウンター（`2/5`）を表示する。

## ブランチ切り替え

`/branch` は2列のブランチ選択子を開く：ブランチ名と直近のコミット。`●` はHEADがいるブランチをマークする。行は現在のブランチ、最近使用されたもの（reflog）、その他のローカルブランチ、リモートトラッキングブランチの順に並ぶ。`Enter` でUIをフリーズせずに切り替える。リモート行はトラッキングするローカルブランチをチェックアウトする。`Ctrl+X` で確認後、マージされていようとされまいと選択されたローカルブランチを削除し、リストを更新する。現在のブランチと他のworktreeで使用中のブランチは拒否される。`/branch <name>` は直接切り替えるか、名前が新しい場合はHEADから作成する。

未コミットの作業は失われることはない：gitが拒否し理由を示す。リプライまたはコマンドの実行中、または未完了のmerge、rebase、cherry-pick、revert、bisect中は切り替えがブロックされる。

## コマンド

| コマンド | 説明 |
| ------------------ | --------------------------------------------- |
| `phi` | インタラクティブTUIを起動 |
| `phi run -p "…"` | 1つのエージェントループをヘッドレスで実行（下記参照） |
| `phi update` | 最新のGitHubリリースをダウンロードしてインストール |
| `phi update --check` | インストールせずに最新リリースを問い合わせる |
| `phi sessions` | このディレクトリの永続化セッションを一覧表示 |
| `phi sessions fork <id>` | 現在のポイントでセッションをコピーし、新しいIDを出力 |
| `phi sessions remove <id>` | このディレクトリの永続化セッションを削除（別名 `rm`；一意なIDプレフィックスで可） |
| `phi mcp …` | MCPサーバーを管理（list、add、remove、call、doctor）— [MCP](#mcp) 参照 |
| `phi plugin …` | 拡張機能を管理（install、list、update、remove）— [拡張機能](#拡張機能) 参照 |
| `phi config` | メタ設定をターミナルUIで編集 — [設定](#設定) 参照 |
| `/sessions` | このディレクトリのセッションを一覧表示（TUI） |
| `/branch` | 作業ブランチを切り替え — [ブランチ切り替え](#ブランチ切り替え) 参照 |
| `/shot` | 名前付きプロンプトを挿入 — [Shots（定型プロンプト）](#shots定型プロンプト) 参照 |
| `/new` | 空の新しいセッションを開始（TUI） |
| `/fork` | 現在のポイントでこのセッションを新しいセッションにコピー（TUI） |
| `/compact` | 閾値を待たずにこのセッションのコンテキストを今すぐ圧縮（TUI） |
| `/diff` | フル画面のgitレビュー — [差分レビュー](#差分レビュー) 参照 |
| `/code` | フル画面のソースおよびMermaidビューア — [コードビューア](#コードビューア) 参照 |
| `!command` | ローカルでシェルコマンドを実行し、出力をトランスクリプトにストリーム；`Esc` でキャンセル |
| `!!command` | `!command` と同じで、出力をモデルのコンテキストにも追加 |

TUIでは、`!command` は `bash -c` を通じてローカルで実行され — エージェントループの外側で。エージェントのビジー状態にはカウントされず、実行中のコマンドは `Esc` でキャンセルでき、進行中のエージェントターンに影響を与えない。

## セッション

セッションはワーキングディレクトリごとに `~/.phi/session/<encoded-cwd>/` の下に、JSONL形式の軌跡として自動的に永続化される。

- `phi sessions` — 現在のディレクトリのセッションID、mtime、プレビューを一覧表示
- TUI内の `/sessions` — 同様の操作をアプリ内で実行
- `/new` — 新しいセッションを開始（新しいID、空のトランスクリプト）
- `/fork` — 現在のポイントで現在のセッションを新しいセッションにコピー（新しいID、同じ会話）して切り替える。ソースはそのまま変化なく実行され続ける
- `/compact` — 自動閾値を待つ代わりに今すぐコンテキストを圧縮。結果（圧縮済み、圧縮対象なし、失敗）はトーストとして届く。`Esc` で実行をキャンセル
- `phi sessions remove <id>` — セッションを削除（`rm` も同様に動作。一意のIDプレフィックスで十分）
- `phi sessions fork <id>` — 現在のポイントでセッションをコピーし、新しいIDを出力。`phi run --session <new-id>` でヘッドレスで継続
- `phi run --session <id>` / `phi run --continue-last` — ヘッドレスで復元

## ヘッドレスモード

```sh
phi run -p "fix the failing test in internal/tools"
```

TUIなしで1つのエージェントループを実行する。人間が読めるログはstderrに出力。`--jsonl` を付けると、機械が読めるイベントがstdoutに1行ずつJSONオブジェクトとして出力される。

フラグ：

| フラグ | 説明 |
| -------------------- | ---------------------------------------------- |
| `-p, --prompt STRING` | 実行するプロンプト（必須） |
| `--jsonl` | 機械が読めるJSONLイベントをstdoutに出力 |
| `--timeout DURATION` | エージェント実行の実時間を制限（例 `10m`；デフォルトでは無効） |
| `--session ID` | IDまたは一意なプレフィックスで永続化セッションを再開 |
| `--continue-last` | このディレクトリの最新の永続化セッションを再開 |
| `--session-dir DIR` | セッションの保存ディレクトリを上書き |
| `--tools LIST` | カンマ区切りの指定した組み込みツールのみを有効化 |
| `--model NAME` | この実行で構成済みの名前付きモデルを使う |

`--tools` は `read,ls,grep` のような組み込みツール名を受け入れる。MCPとエージェントツールは設定されている場合に引き続き追加される。このフラグは組み込みツールセットのみをスコープする。

`phi run` のモデル優先順位は `--model` > 構成モデル > `PHI_MODEL`。未知の `--model` 名はループ開始前に失敗し、終了コード3で終了する。

終了コード：`0` 成功 · `1` ランタイム/LLMエラー · `3` 構成/使用法エラー。

## スキル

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

## Shots（定型プロンプト）

Shot は `/shot` で入力欄に挿入する名前付きプロンプトです。グローバルファイルは
`~/.phi/shots.md`、プロジェクトでは `<project>/.phi/shots.md` も使えます。
プロジェクトの項目が先に表示され、同じ名前のグローバル項目を上書きします。
選択したプロンプトは現在の下書きに追加され、自動送信されません。

```markdown
# Shots

## Simplify

この diff を読み、簡潔にできる箇所を探してください。

不要な抽象化や価値の低いテストは避けてください。

簡潔にできる箇所がなければ、その旨を伝えてください。

## Review

この変更の正しさとテストが十分かを確認してください。
```

レベル2の見出しが Shot 名で、次のレベル2見出しまでの本文が完全なプロンプトです。
下位の見出しとフェンスコードブロック内の `##` はプロンプトの一部です。
最初の Shot より前のテキストはドキュメント説明としてのみ使われます。
各ファイル内で名前は一意にし、すべての Shot に空でない本文が必要です。
選択画面ではプロンプト自体をプレビューし、独立した説明はありません。
`/shot` を実行するたびに両方のファイルを再読み込みします。

## 拡張機能

拡張機能はstdin/stdoutを介して**PXB**バイナリプロトコルで通信するネイティブバイナリである（作者SDK：Go `github.com/pulseaiclub/phi/ext/go/phi`、Rust [`ext/rust`](ext/rust) `phi-ext`、TypeScript [`ext/ts`](ext/ts) `@pulseaiclub/phi-ext`）。ツール/セッションイベントにサブスクライブし、LLMツールを登録し、スラッシュコマンドを追加する。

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

Apple Siliconでのコーデックのスループット（リリース版、シングルスレッド）：

| 実装 | Hello encode+decode | Frame write+read（インメモリ） | Allocs |
|---|---|---|---|
| Rust PXB（`phi-ext`） | ~0.12 µs | ~0.06 µs | — |
| Go PXB（`ext/go/pxb`） | ~0.11 µs | ~0.05 µs | 3 / op |
| Go JSON lines | ~1.2 µs | — | 15 / op |

JSON linesに対する約10倍の差はプロトコル（固定ヘッダー + タグ付きフィールド）によるものであり、言語によるものではない — RustとGoは同じコーデック作業でノイズ内。実際の拡張機能レイテンシは、プロセスのspawnとパイプRTTが支配的。リプローブ：`ext/rust` で `cargo run --release --example bench`。

## MCP

**100個のMCPサーバーを設定しても、呼び出すまでスキーマトークンはほぼゼロ。**

ほとんどのMCPホストは、質問する前にすべての `tools/list` スキーマをモデルコンテキストに流し込む — ブラウザ系のスタックだけで5万以上のトークンを消費する。phiはそうしない。

代わりにMCPは通常のツール上の**URL名前空間**であり、システムプロンプトには設定された**サーバー名**（スキーマなし）が一覧表示される：

| 動作 | 呼び出し |
| --- | --- |
| サーバー上のツールを一覧 | `ls mcp://<server>/tools/` |
| 簡潔なパラメータ概要を取得 | `read mcp://<server>/tools/<tool>` |
| 実行 | `write mcp://<server>/tools/<tool>`、contentにJSON引数 |

フロー：プロンプトからサーバーを選択 → `ls` → `read` → `write`。サブプロセスは初回使用時に**レイジー**に起動する。参照は利用可能なツールを一覧表示し、実行は選択したMCPツールを呼び出して結果を返す。

```sh
phi mcp add browsermcp -- npx @browsermcp/mcp@latest
phi mcp doctor
# TUIでは、モデルはMCPの存在を推測せずに設定済みサーバーを使える
```

構成：`~/.phi/mcp.json`（プロジェクトの `<cwd>/.phi/mcp.json` が名前単位で上書き）。`PHI_MCP=off` で無効化。v1ではstdioとHTTPをサポート。

完全ガイド：[doc/mcp.md](doc/mcp.md)。

## サブエージェント

サブエージェントツール（`agent_spawn`、`agent_wait` など）は**デフォルトでオン**。セッションをスリムに保つには、`~/.phi/config.yaml` で無効にする：

```yaml
agents:
  enabled: false
```

または、パレットから現在のセッションで切り替える：settings → agents。無効化すると、これらのツールは登録されず、モデルはジョブをスポーンできない。

ロール別モデルのデフォルト（オプション）は `agents.models` の下にあり、スポーン時に各ロールがどの構成済みモデル名を使うかを指定する。省略されたロールは親セッションモデルを継承する。現在のセッションのみ一時的に切り替える：settings → agents → models → explore|review|worker（settings → modelでEnterするのと同じセッション固有のセマンティクス；`config.yaml` に書き込まない）。モデルピッカーでCtrl+S、その後Y/Enterでハイライトされたモデルをグローバルデフォルトとして保存する。

サブエージェント自体は**ロール**（`explore` デフォルト | `review` | `worker`）を使う：

| ロール | ツール | 用途 |
|------|--------|---------|
| `explore` | write/editなし；ハード拒否を除きbash可 | 多段の調査 / 構造の把握 |
| `review` | exploreと同じ | 差分 / チェック；レポートのみ |
| `worker` | ネスト以外の全ツール；ハード拒否を除きbash可 | スコープの定まった自己完結した編集 |

デフォルトはexplore（編集不可）。スコープ化された変更を隔離されたコンテキストで実装する場合はworkerを優先する。

## ツール

モデルが呼び出せる組み込みツール（`internal/tools/` 参照）：

| ツール | 用途 |
| -------------- | -------------------------------------------- |
| `bash` | 作業ディレクトリでシェルコマンドを実行 |
| `read` | ファイルを読み取る |
| `write` | ファイルに書き込む |
| `edit` | ファイルの対象箇所を編集 |
| `grep` | ファイル横断の正規表現検索 |
| `find` | ファイルパターン（fd） |
| `ls` | ディレクトリ一覧 |
| `agent_spawn` | 隔離されたサブエージェントジョブを開始（非同期） |
| `agent_wait` | ジョブを待機；短いサマリーのみ返す |

サブエージェントのトランスクリプトは `~/.phi/jobs/<id>/` の下に存在し、親コンテキストに**注入されない** — wait/taskのサマリーのみ注入される。

高速検索ツール（`fd`, `ripgrep`）は、初回起動時に見つからない場合に `~/.phi/bin` にダウンロードされる。

ソースツリーマップは [プロジェクト構成](doc/project-layout.md) を参照。

開発環境の設定、コードスタイル、コミット規約は [CONTRIBUTING.md](CONTRIBUTING.md) を参照。
