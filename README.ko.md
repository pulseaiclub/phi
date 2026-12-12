<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">터미널에서 쓰는 가볍고 빠른 AI 코딩 에이전트.</p>

<p align="center">
  <a href="https://pulseaiclub.github.io/"><img alt="문서" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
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

- 15 MB · ~31 ms · 서브 에이전트 · 앵커 기반 느슨한 편집 · 점진적 MCP · PXB 확장 기능 · 네이티브 diff 리뷰와 코드 선택 · OpenAI / Anthropic / Gemini

![phi 시작 화면](assets/phi.png)

![phi TUI](assets/image.png)

- [스폰서](#스폰서)
- [문서](https://pulseaiclub.github.io/docs/getting-started/)
- [빠른 시작](#빠른-시작)
- [리소스 사용량](#리소스-사용량)
- [설정](#설정)
- [대화형 모드](#대화형-모드)
- [Diff 리뷰](#diff-리뷰)
- [코드 뷰어](#코드-뷰어)
- [명령어](#명령어)
- [세션](#세션)
- [헤드리스 모드](#헤드리스-모드)
- [스킬](#스킬)
- [Shots(자주 쓰는 프롬프트)](#shots자주-쓰는-프롬프트)
- [확장 기능](#확장-기능)
- [MCP](#mcp)
- [도구](#도구)
- [프로젝트 구조](doc/project-layout.md)

## 스폰서

phi 후원에 관심이 있으신가요? <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a>으로 연락해 주세요.

<table>
<tr>
<tr>
<td align="center" width="50%"><a href="https://mozhenzhen.com/go/phi"><img src="assets/sponsor/mozz-en.png" alt="Mozhenzhen" width="100%" /></a></td>
<td valign="top" width="50%">🐼 <strong>파트너 추천: AI에 돈을 더 내지 마세요! 비싼 API? 가짜 모델? 바가지? 구매 전에 <a href="https://mozhenzhen.com/go/phi">Mozhenzhen</a>에서 확인하세요:</strong><br/><br/>🏷️ <strong>토큰 값이 너무 비싸다면? [가격 비교]</strong> 2,000개 이상 모델 · 35만 개 이상 판매 목록. 공식 구독, API 중계, 종량제 요금을 나란히 비교합니다.<br/>🛡️ <strong>가짜 모델이나 성능을 낮춘 모델이 걱정된다면? [진위 확인]</strong> 5,000개 이상 API 중계 서비스 · 10만 건의 검증 보고서. 실제 개발자 후기를 보고 모델의 진위를 확인합니다.<br/>🧭 <strong>믿을 만한 계정이나 충전처를 찾는다면? [계정 및 충전 안내]</strong> 1,200개 이상 판매자 · 2만 개 이상 상품(계정, 충전, 팀 좌석)의 가격, 배송 속도, 보증 조건을 미리 공개합니다.<br/>🎁 <strong>무료 API 크레딧을 찾는다면? [무료 혜택]</strong> 매일 갱신되는 무료 요금제, 프로모션, 커뮤니티 중계 허브를 언제든 받을 수 있습니다.<br/>⭐ <strong>항상 무료 · Mozhenzhen은 AI 서비스를 판매하지 않으며, 순위는 오직 데이터로만 매깁니다</strong> 👉 지금 확인하기: <a href="https://mozhenzhen.com/go/phi">mozhenzhen.com</a></td>
</tr>
</table>

## 빠른 시작

최신 릴리스 설치 (macOS / Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows (PowerShell 5.1 이상):

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

처음 실행하려면 모델이 필요합니다. 설정 편집기를 여세요(`~/.phi` 구조를 만들고
`~/.phi/config.yaml`을 작성합니다):

```sh
phi config
```

또는 한 번만 실행할 때는 환경 변수를 설정합니다:

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
```

그다음 TUI를 시작합니다:

```sh
phi
```

또는 소스에서 직접 빌드합니다(Go 1.26.3 이상, `go.mod` 참고):

```sh
make build          # produces ./phi
make install        # build and install into $GOBIN
```

처음 시작하면 phi가 `~/.phi/` 아래에 다음 디렉터리를 자동으로 만듭니다:

- `bin/` — 내려받은 검색 도구(`fd`, `rg`)
- `skills/` — 전역 `SKILL.md` 파일
- `extensions/` — 설치한 확장 기능([doc/extensions.md](doc/extensions.md) 참고)
- `session/` — 저장된 세션, 프로젝트 디렉터리마다 폴더 하나
- `jobs/` — 서브 에이전트 기록, 작업(job)마다 폴더 하나

검색 도구(`fd`, `rg`)가 없으면 백그라운드에서 `~/.phi/bin`으로 내려받습니다.

TUI는 모델에 네 가지 핵심 도구 `read`, `write`, `edit`, `bash`와
`grep`, `find`, `ls`를 제공합니다. 모델은 이 도구들로 요청을 처리합니다.
외부 HTTP 요청은 MCP를 설정하면 사용할 수 있습니다.

## 리소스 사용량

가벼운 것만으로는 부족합니다. phi는 즉각 반응하고, 부하가 걸려도 자원을 적게 쓰도록 만들어졌습니다.
phi의 수치는 macOS arm64에서 불필요한 정보를 제거한 릴리스 빌드(`CGO_ENABLED=0`, `-ldflags="-s -w"`)로
측정했습니다. 다른 도구의 수치는 공개된 Linux PSS / 대화형 PTY 측정값입니다.

### 첫 화면 표시까지 걸리는 시간

<p align="center">
  <img src="assets/perf-first-frame.png" alt="첫 화면 표시까지 걸리는 시간: phi 0.031초, 다른 터미널 하네스와 비교" width="900">
</p>

### 유휴 메모리 · 세션 1개

<p align="center">
  <img src="assets/perf-ram-1.png" alt="유휴 메모리, 세션 1개: phi 21.2MB, 다른 터미널 하네스와 비교" width="900">
</p>

### 유휴 메모리 · 세션 10개

<p align="center">
  <img src="assets/perf-ram-10.png" alt="유휴 메모리, 세션 10개: phi 221MB, 다른 터미널 하네스와 비교" width="900">
</p>

| 항목 | phi |
| --- | ---: |
| 릴리스 바이너리 | **~15 MB** |
| 유휴 RSS (세션 1개) | **~21 MB** |
| 유휴 세션 10개 (총 RSS) | **~221 MB** |
| 첫 화면 표시까지 걸리는 시간 | **~31 ms** (26–49 ms) |
| 콜드 `go build` (빈 `GOCACHE`) | **~5.5 s** |
| 웜 리빌드 | **~0.7 s** |
| Go 소스 (테스트 제외) | **~54k줄** (빈 줄 제외 ~49k) / 파일 345개 |
| Go 패키지 | **84개** |
| 직접 모듈 의존성 | **8개** |
| 링크된 런타임 | 시스템 라이브러리만 사용 (Node / Electron / Python 없음) |

시간, 메모리, 크기 항목은 위의 macOS arm64 환경에서 측정했으며, 처음 공개한 뒤로
다시 측정하지 않았습니다. 소스, 패키지, 의존성 항목은 2026년 11월(2026-11-11)에
main 브랜치를 기준으로 다시 측정했습니다:

- 소스: 루트 모듈에서 git이 추적하는, 테스트가 아닌 `*.go` 파일(`ext/` 제외)을
  `wc -l`(줄 수)과 `grep -cv '^\s*$'`(빈 줄 제외 줄 수)로 셌습니다.
  `cloc`과 `tokei`를 사용할 수 없었기 때문입니다.
- 패키지: 루트 모듈에서 `.go` 파일이 들어 있는 디렉터리(별도 모듈인 `ext/` 제외).
  `go list ./...`와 같습니다.
- 직접 의존성: `go.mod`의 `require` 블록 중 `// indirect`가 아닌 항목.

## 설정

phi는 `~/.phi/config.yaml`(표준 YAML)을 읽습니다. 한 번만 실행할 때는 환경 변수가
이 설정을 덮어씁니다. `phi config`는 같은 파일을 편집하는 전체 화면 터미널 편집기를
엽니다. 저장하기 전까지는 아무것도 기록되지 않으며, 이전 파일은
`config.yaml.bak`으로 보관됩니다.

```
phi config keys
  ↑↓ ←→      move / cycle a value        a   add a model
  ⏎          edit or open a picker       d   delete the focused row
  esc        close, or quit              f   fetch model ids from the provider
  ^s         save                        s   save        q  quit
```

빈 칸은 "설정하지 않음", 즉 로더가 채워 넣을 값을 뜻합니다. 그 값은
입력란의 안내 문구(placeholder)로 표시됩니다.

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

기본 제공 프리셋과 thinking 전송 형식: [doc/models.md](doc/models.md).

환경 변수로 덮어쓰기:

| 변수             | 덮어쓰는 항목      |
| ---------------- | ------------------ |
| `PHI_API_KEY`    | `models[].api_key` (기본 모델) |
| `PHI_MODEL`      | 설정된 모델이 없을 때 쓰는 대체 모델 이름 |
| `PHI_BASE_URL`   | `models[].base_url` (기본 모델) |
| `PHI_SKILL_PATH` | `skill_path`       |
| `PHI_THINK_LEVEL` | `models[].think_level` (기본 모델, `off`로 끔) |
| `PHI_PROMPT_HISTORY` | 입력창의 이전 프롬프트 불러오기 (`on`으로 켬, 기본은 꺼짐. 프로젝트 세션 디렉터리에 `prompts.json`을 기록) |

제공자(provider) 연결은 명시적인 `api` 필드(`OpenAI` / `Anthropic` /
`Gemini`)로 정합니다. [지원 모델](doc/models.md)을 참고하세요.

### 작업 공간 구조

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

## 대화형 모드

`phi`를 실행하면 TUI가 시작됩니다. 위쪽에는 대화 기록, 아래쪽에는 입력 편집기,
맨 아래에는 현재 작업을 보여 주는 상태 표시줄이 있습니다. 새 릴리스가 나오면
상태 표시줄에 `0.2.0 available · phi update` 같은 안내가 표시됩니다.

어시스턴트의 출력은 Markdown(CommonMark/GFM)으로 렌더링됩니다. 제목, 강조,
취소선, 링크, 인용, 목록, 작업 체크박스, 표는 현재 테마에 맞춰 표시되고,
코드 블록에는 흐린 색의 언어 이름과 언어별 구문 강조가 적용됩니다.
구조 기호(`#`, `` ` ``, `*`)는 표시되지 않습니다.

편집기 기능:

- `@` — 파일 퍼지 검색 선택기 (`@`를 입력하고 경로를 입력하기 시작)
- `/` — 슬래시 명령어 선택기 (`/sessions`, `/branch`, `/skill`, `/shot`, `/new`, `/fork`, `/compact`, `/diff`, `/code`)
- `?` — 단축키 도움말 선택기 (`/`, `!`, `!!`, `@`와 키 바인딩 목록, `Esc`로 닫기)
- `!command` — 셸 명령어를 로컬에서 실행하고 출력을 대화 기록에 실시간으로
  표시 ([명령어](#명령어) 참고)
- `Ctrl+K` — 명령 팔레트: 설정 → 모델 / 테마 / 에이전트(역할별 모델 포함) / thinking / 디버그, 그리고 확장 기능 관리(`extensions`). 스킬을 고르려면 `/skill`을 사용하세요.

### 키보드 단축키

| 키             | 동작                            |
| -------------- | ------------------------------- |
| `Ctrl+C`       | phi 종료                        |
| `Esc`          | 실행 중인 에이전트 취소 / 선택기 닫기 |
| `Ctrl+K`       | 명령 팔레트 열기/닫기           |
| `Ctrl+A`       | 줄의 처음으로 이동              |
| `Ctrl+E`       | 줄의 끝으로 이동                |
| `Ctrl+U`       | 입력창의 텍스트, 이미지, 스킬 지우기 |
| `Ctrl+V`       | 텍스트 붙여 넣기, 또는 클립보드의 이미지 첨부 |
| `Shift+Enter`  | 입력창에서 줄 바꿈              |
| `Ctrl+Shift+C` | 선택한 대화 기록 텍스트 복사    |

테마: `Dark`(기본), `Darcula`, `Pink`, `Terminal`. 시작 테마는
`~/.phi/config.yaml`의 `theme:` 키(`phi config`의 Appearance)로 정합니다.
팔레트의 설정 → 테마에서는 바로 바꿔 볼 수 있고, 거기서 `Ctrl+S`를 누르면
선택한 테마가 시작 테마로도 저장됩니다.

## Diff 리뷰

`/diff`는 TUI 안에서 쓰는 전체 화면 git 리뷰입니다. 터미널을 떠나지 않고
변경 사항을 읽고, 줄마다 메모를 남기고, 그 메모를 에이전트에게 넘길 수 있습니다.

| 명령어 | 열리는 내용 |
| --- | --- |
| `/diff` | 작업 트리 (`git diff`) |
| `/diff staged` | 스테이징된 변경 사항 |
| `/diff HEAD` | 마지막 커밋 (`git show`) |
| `/diff @path` | 해당 파일만. `@`는 파일 자동 완성에서 나오며, `--` 구분자는 자동으로 붙습니다 |
| `/diff staged @a.go @b.go` | 두 파일의 스테이징된 변경 사항 |
| `/diff HEAD @path` | 해당 파일을 `HEAD`와 비교 |
| `/diff main..feat @path` | 해당 파일을 범위에 걸쳐 비교 |

`/diff -- <argv>`는 diff 대신 지정한 git 명령어를 실행합니다.
예: `/diff -- git show HEAD~1`.

슬래시 선택기에서 Enter를 누르면 입력창에 `/diff`와 공백이 입력되고, 전송하면 열립니다. 화면 안에서는
`s` 좌우 비교, `i` 메모 추가/편집, `x` 삭제, `a` 메모를 에이전트에게 보내기,
`?` 도움말, `q` / `Esc` 닫기를 쓸 수 있습니다. 메모는 이 화면의 메모리에만 있으므로
다른 diff로 바꾸면 사라지고, 디스크에는 아무것도 기록되지 않습니다.

## 코드 뷰어

`/code <path>[:line]`은 전체 화면 소스 뷰어를 엽니다. 구문 강조,
CJK 문자를 고려한 커서(`j`/`k`, `h`/`l`, `gg`/`G`, 단어 이동 `w`/`W`/`b`/`B`), 파일 내 검색(`/` 다음 `n`/`N`),
`:line`으로 줄 이동을 지원합니다. `v`로 여러 줄을, `p`로 커서가 있는 문단을 선택한 뒤
`a`를 누르면 선택한 부분이 모델이 읽을 수 있는 `path:12-18` 형식의 참조로
채팅 입력창에 들어갑니다. 이 창은 파일을 직접 읽으며, 민감한 경로(`~/.ssh`, `.env`, …),
바이너리, 8 MiB를 넘는 파일은 알림을 띄우고 열지 않습니다.

Mermaid 소스(`*.mmd`, `*.mermaid`, `*.flow`)는 텍스트 대신 다이어그램으로 표시됩니다. 뷰어는 터미널 크기에 맞춘 전체 화면 Unicode 아트로 렌더링하고 테마 색상을 적용합니다. `s`를 눌러 다이어그램과 Mermaid 소스를 전환하고, `c`로 소스를 복사하며, `h`/`l`로 터미널보다 넓은 다이어그램을 좌우로 이동할 수 있습니다. 읽거나 그릴 수 없는 파일은 뷰어를 닫는 대신 실패 이유를 표시합니다.

`Esc`를 누르면 닫히고, 검색 중이면 `/`를 눌렀던 위치로 돌아가며 검색을 취소합니다.
상태 줄에는 읽는 동안 경로, 커서 위치, 줄 수가, `v`가 켜져 있는 동안 선택 크기가,
검색 중에는 일치 항목 번호(`2/5`)가 표시됩니다.

## 브랜치 전환

`/branch`는 브랜치 이름과 마지막 커밋, 두 열로 된 선택기를 엽니다. `●`는
HEAD가 있는 브랜치를 표시합니다. 목록은 현재 브랜치, 최근 브랜치(reflog), 그 밖의 로컬 브랜치,
원격 추적 브랜치 순으로 나옵니다. `Enter`를 누르면 화면이 멈추지 않고 브랜치가 바뀌며,
원격 브랜치를 고르면 그 브랜치를 추적하는 로컬 브랜치로 체크아웃합니다. `Ctrl+X`는 확인을 거친 뒤
병합 여부와 상관없이 로컬 브랜치를 삭제하고 목록을 새로 고칩니다. 현재 브랜치와
다른 worktree에서 쓰는 브랜치는 삭제할 수 없습니다. `/branch <name>`은 해당 브랜치로 전환하고,
없는 이름이면 HEAD에서 새 브랜치를 만듭니다.

커밋하지 않은 작업은 절대 사라지지 않습니다. git이 전환을 거부하고 그 이유를 보여 줍니다.
응답이나 명령어가 실행되는 중이거나, merge, rebase, cherry-pick, revert, bisect가
끝나지 않은 상태에서는 전환할 수 없습니다.

## 명령어

| 명령어             | 설명                                          |
| ------------------ | --------------------------------------------- |
| `phi`              | 대화형 TUI 시작                               |
| `phi run -p "…"`   | 에이전트 루프를 헤드리스로 한 번 실행 (아래 참고) |
| `phi update`       | 최신 GitHub 릴리스를 내려받아 설치            |
| `phi update --check` | 설치하지 않고 최신 릴리스만 확인            |
| `phi sessions`     | 이 디렉터리에 저장된 세션 목록                |
| `phi sessions fork <id>` | 세션을 현재 시점에서 복사하고 새 id 출력 |
| `phi sessions remove <id>` | 이 디렉터리에 저장된 세션 삭제 (별칭 `rm`, 고유한 id 앞부분만 써도 됨) |
| `phi mcp …`        | MCP 서버 관리 (list, add, remove, call, doctor) — [MCP](#mcp) 참고 |
| `phi plugin …`     | 확장 기능 관리 (install, list, update, remove) — [확장 기능](#확장-기능) 참고 |
| `phi config`       | 터미널 UI에서 메타 설정 편집 — [설정](#설정) 참고 |
| `/sessions`        | 이 디렉터리의 세션 목록 (TUI)                 |
| `/branch`          | 작업 브랜치 전환 — [브랜치 전환](#브랜치-전환) 참고 |
| `/shot`            | 이름이 있는 프롬프트 초안 삽입 — [Shots(자주 쓰는 프롬프트)](#shots자주-쓰는-프롬프트) 참고 |
| `/new`             | 비어 있는 새 세션 시작 (TUI)                  |
| `/fork`            | 현재 세션을 지금 시점에서 새 세션으로 복사 (TUI) |
| `/compact`         | 임계값을 기다리지 않고 지금 이 세션의 컨텍스트 압축 (TUI) |
| `/diff`            | 전체 화면 git 리뷰 — [Diff 리뷰](#diff-리뷰) 참고 |
| `/code`            | 전체 화면 소스 및 Mermaid 뷰어 — [코드 뷰어](#코드-뷰어) 참고 |
| `!command`         | 셸 명령어를 로컬에서 실행하고 출력을 대화 기록에 실시간 표시, `Esc`로 취소 |
| `!!command`        | `!command`와 같으며, 출력을 모델 컨텍스트에도 추가 |

TUI에서 `!command`는 에이전트 루프 밖에서 `bash -c`로 로컬 실행됩니다.
에이전트의 작업 중 상태에 포함되지 않으며, 실행 중인 명령어는 진행 중인 에이전트 작업에
영향을 주지 않고 `Esc`로 취소할 수 있습니다.

## 세션

세션은 작업 디렉터리별로 `~/.phi/session/<encoded-cwd>/` 아래에
JSONL 기록으로 자동 저장됩니다.

- `phi sessions` — 현재 디렉터리의 세션 id, 수정 시각, 미리보기 목록
- TUI의 `/sessions` — 같은 기능을 앱 안에서
- `/new` — 새 세션 시작 (새 id, 빈 대화 기록)
- `/fork` — 현재 세션을 지금 시점에서 새 세션으로 복사(새 id, 같은 대화)하고
  그 세션으로 전환합니다. 원래 세션은 그대로 계속 실행됩니다
- `/compact` — 자동 임계값을 기다리지 않고 지금 컨텍스트를 압축합니다. 결과(압축 완료,
  압축할 내용 없음, 실패)는 알림으로 표시되며, `Esc`로 취소할 수 있습니다
- `phi sessions remove <id>` — 세션 삭제 (`rm`도 사용 가능, 고유한 id 앞부분만 써도 됨)
- `phi sessions fork <id>` — 세션을 현재 시점에서 복사하고 새 id를 출력합니다.
  `phi run --session <new-id>`로 헤드리스로 이어서 진행할 수 있습니다
- `phi run --session <id>` / `phi run --continue-last` — 헤드리스로 이어서 실행

## 헤드리스 모드

```sh
phi run -p "fix the failing test in internal/tools"
```

TUI 없이 에이전트 루프를 한 번 실행합니다. 사람이 읽는 로그는 stderr로 나가고,
`--jsonl`을 쓰면 기계가 읽을 수 있는 이벤트가 한 줄에 JSON 객체 하나씩 stdout으로 나갑니다.

플래그:

| 플래그               | 설명                                           |
| -------------------- | ---------------------------------------------- |
| `-p, --prompt STRING`| 실행할 프롬프트 (필수)                         |
| `--jsonl`            | JSONL 이벤트를 stdout으로 출력                 |
| `--timeout DURATION` | 에이전트 실행 시간 제한 (예: `10m`, 기본은 제한 없음) |
| `--session ID`       | id 또는 고유한 앞부분으로 저장된 세션 이어서 실행 |
| `--continue-last`    | 이 디렉터리의 가장 최근 세션 이어서 실행       |
| `--session-dir DIR`  | 세션 저장 디렉터리 변경                        |
| `--tools LIST`       | 쉼표로 구분한 기본 도구만 사용                 |
| `--model NAME`       | 이번 실행에 설정된 모델 이름 사용              |

`--tools`에는 `read,ls,grep` 같은 기본 도구 이름을 넣습니다. MCP와 에이전트 도구는
설정되어 있으면 계속 추가되며, 이 플래그는 기본 도구 범위만 정합니다.

`phi run`의 모델 우선순위는 `--model` > 설정의 모델 > `PHI_MODEL`입니다.
알 수 없는 `--model` 이름을 쓰면 루프를 시작하기 전에 실패하고 종료 코드 3으로 끝납니다.

종료 코드: `0` 성공 · `1` 실행/LLM 오류 ·
`3` 설정/사용법 오류.

## 스킬

스킬(Skills)은 YAML 프런트매터와 Markdown 본문으로 된 `SKILL.md` 파일이 들어 있는
디렉터리입니다. `~/.phi/skills/`(또는 `skill_path` / `PHI_SKILL_PATH`)에서 불러와
에이전트의 컨텍스트에 넣으므로, 모델에게 재사용할 수 있는 절차를 줄 수 있습니다:

Agent Skills 위치인 `~/.agents/skills/`와 `.agents/skills/`도 읽으므로, 다른 에이전트용으로
설치한 스킬 팩을 별도 설정 없이 여기서도 쓸 수 있습니다. 프로젝트의 `.agents/skills/` 디렉터리는
작업 디렉터리에서 위쪽으로 올라가며 찾고, 저장소 루트가 있으면 그곳에서 멈춥니다.
루트는 `skill_path`, `~/.agents/skills`, 프로젝트 디렉터리 순서로 검색하며,
두 곳에 같은 이름의 스킬이 있으면 먼저 찾은 루트가 우선합니다. `skill_path`나
`PHI_SKILL_PATH` 앞의 `~`는 홈 디렉터리로 바뀝니다.

카탈로그와 `/skill` 선택은 에이전트에게 `skills://My%20Skill` 같은 URL을 줍니다.
`read`는 그 URL의 `SKILL.md`나, `skills://My%20Skill/scripts/check.sh` 같은 URL의
포함 파일을 엽니다. 셸 명령어에는 URL이 아니라 `read`가 보여 주는 파일 시스템 경로를 쓰세요.

> **보안:** 스킬 파일은 신뢰할 수 있는 입력이 아니라 작업 공간의 내용입니다. 프로젝트의
> `.agents/skills/`는 확인 없이 불러옵니다. 체크아웃한 코드를 믿기 전에 `AGENTS.md`를
> 검토하듯이 스킬도 검토하세요.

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

`disable-model-invocation: true`는 스킬을 시스템 프롬프트 카탈로그에서 뺍니다.
직접 요청할 때만 쓰고 싶은 스킬에 알맞습니다. 이 스킬은 `/skill` 목록에는 남아 있고,
거기서 고르면 그대로 적용됩니다. 대소문자 구분 없이 `true`일 때만 인정되며,
다른 값은 모두 `false`로 봅니다. 이것은 카탈로그 필터일 뿐 접근 제어가 아닙니다.
모델은 `ls` / `find`로 여전히 파일을 찾을 수 있습니다.

TUI에서는 `/skill`을 입력하고 목록에서 항목을 고른 뒤, 선택한 스킬이 적용된 상태로
메시지를 보내면 됩니다.

## Shots(자주 쓰는 프롬프트)

Shot은 `/shot`으로 입력창에 삽입하는 이름 있는 프롬프트입니다. 전역 파일은
`~/.phi/shots.md`이며, 프로젝트에서 `<project>/.phi/shots.md`도 제공할 수 있습니다.
프로젝트 항목이 먼저 표시되고, 같은 이름의 전역 항목을 덮어씁니다. 선택한 프롬프트는
현재 초안에 추가되며 자동으로 전송되지 않습니다.

```markdown
# Shots

## Simplify

이 diff를 읽고 단순화할 수 있는 부분을 찾아주세요.

불필요한 추상화와 가치가 낮은 테스트는 피하세요.

단순화할 부분이 없다면 그렇게 말해주세요.

## Review

이 변경의 정확성과 테스트가 충분한지 검토해주세요.
```

2단계 제목이 Shot 이름이며, 다음 2단계 제목까지의 본문이 전체 프롬프트입니다.
하위 제목과 펜스 코드 블록 안의 `##`는 프롬프트에 포함됩니다. 첫 Shot 이전의
텍스트는 문서 설명으로만 사용됩니다. 각 파일에서 이름은 고유해야 하며, 모든
Shot에는 비어 있지 않은 본문이 필요합니다. 선택기는 프롬프트 자체를 미리 보여
주며 별도의 설명은 없습니다. `/shot`을 실행할 때마다 두 파일을 다시 읽습니다.

## 확장 기능

확장 기능(Extensions)은 stdin/stdout으로 **PXB** 바이너리 프로토콜을 주고받는
네이티브 바이너리입니다(작성용 SDK: Go `github.com/pulseaiclub/phi/ext/go/phi`, Rust
[`ext/rust`](ext/rust)(`phi-ext`), TypeScript
[`ext/ts`](ext/ts)(`@pulseaiclub/phi-ext`)). 확장 기능은 도구/세션 이벤트를 구독하고,
LLM 도구를 등록하고, 슬래시 명령어를 추가할 수 있습니다.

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

`~/.phi/extensions/<name>/` 아래에 바이너리를 가리키는 `phi.yaml`과 함께 설치합니다.
TUI에서는 `Ctrl+K` → **extensions**. `PHI_EXTENSIONS=off`로 끌 수 있습니다.
전체 안내: [doc/extensions.md](doc/extensions.md).

Apple Silicon에서의 코덱 처리 성능(릴리스 빌드, 단일 스레드):

| 구현 | Hello 인코딩+디코딩 | 프레임 쓰기+읽기 (메모리 내) | 할당 |
|---|---|---|---|
| Rust PXB (`phi-ext`) | ~0.12 µs | ~0.06 µs | — |
| Go PXB (`ext/go/pxb`) | ~0.11 µs | ~0.05 µs | 3 / op |
| Go JSON lines | ~1.2 µs | — | 15 / op |

JSON lines 대비 약 10배 차이는 언어가 아니라 프로토콜(고정 헤더 + 태그가 붙은 필드)에서
나옵니다. 같은 코덱 작업에서 Rust와 Go의 차이는 오차 범위 안입니다. 실제 확장 기능의 지연 시간은
어차피 프로세스 생성과 파이프 왕복 시간(RTT)이 대부분을 차지합니다. 다시 측정하려면
[`ext/rust`](ext/rust)에서 `cargo run --release --example bench`를 실행하세요.

## MCP

**MCP 서버를 100개 설정해도, 실제로 호출하기 전까지 스키마 토큰은 거의 0입니다.**

대부분의 MCP 호스트는 질문을 하기도 전에 모든 `tools/list` 스키마를 모델 컨텍스트에
넣습니다. 브라우저 관련 도구만으로도 5만 토큰 이상을 쓸 수 있습니다. phi는 그렇지 않습니다.

대신 phi에서 MCP는 일반 도구 위의 **URL 네임스페이스**이고, 시스템 프롬프트에는 설정된 **서버 이름**만 나열됩니다(스키마 없음):

| 작업 | 호출 |
| --- | --- |
| 서버의 도구 목록 보기 | `ls mcp://<server>/tools/` |
| 간단한 매개변수 요약 가져오기 | `read mcp://<server>/tools/<tool>` |
| 호출하기 | `write mcp://<server>/tools/<tool>` (내용 = JSON 인수) |

흐름: 프롬프트에서 서버를 고름 → `ls` → `read` → `write`. 하위 프로세스는 처음 쓸 때 **지연 시작**됩니다.
목록 보기는 사용할 수 있는 도구를 보여 주고, 호출은 선택한 MCP 도구를 실행해 결과를 돌려줍니다.

```sh
phi mcp add browsermcp -- npx @browsermcp/mcp@latest
phi mcp doctor
# TUI에서는 모델이 MCP를 사용할 수 있는지 추측할 필요 없이 설정된 서버를 바로 사용할 수 있습니다.
```

설정: `~/.phi/mcp.json` (프로젝트의 `<cwd>/.phi/mcp.json`이 같은 이름을 덮어씀).
`PHI_MCP=off`로 끌 수 있습니다. v1에서는 Stdio와 HTTP를 지원합니다.

전체 안내: [doc/mcp.md](doc/mcp.md).

## 서브 에이전트

서브 에이전트 도구(`agent_spawn`, `agent_wait`, …)는 **기본으로 켜져 있습니다**.
세션을 가볍게 유지하려면 `~/.phi/config.yaml`에서 끄세요:

```yaml
agents:
  enabled: false
```

또는 팔레트의 설정 → 에이전트에서 현재 세션에 한해 켜고 끌 수 있습니다.
끄면 해당 도구가 등록되지 않아 모델이 작업(job)을 만들 수 없습니다.

`agents.models` 아래의 역할별 기본 모델(선택 사항)은 각 역할이 생성될 때 어떤 설정 모델 이름을
쓸지 정합니다. 지정하지 않은 역할은 상위 세션의 모델을 물려받습니다. 현재 세션에서만 바꾸려면
설정 → 에이전트 → 모델 → explore|review|worker를 사용하세요(설정 → 모델에서 Enter를 누를 때와
같이 현재 세션에만 적용되며, `config.yaml`에는 기록하지 않습니다). 모델 선택기에서
Ctrl+S 다음 Y/Enter를 누르면 선택한 모델이 전역 기본값으로도 저장됩니다.

서브 에이전트는 **역할**(`explore` 기본 | `review` | `worker`)을 가집니다:

| 역할 | 도구 | 용도 |
|------|--------|---------|
| `explore` | write/edit 없음, bash는 금지 명령어 외 허용 | 여러 단계의 탐색 / 구조 파악 |
| `review` | explore와 같음 | diff 검토 / 점검, 보고만 함 |
| `worker` | 중첩 외 모든 도구, bash는 금지 명령어 외 허용 | 범위가 정해진 독립적인 수정 |

기본값은 explore(수정 없음)입니다. 독립된 컨텍스트에서 범위가 정해진 변경을 구현하는 작업이라면 worker가 낫습니다.

## 도구

모델이 호출할 수 있는 기본 도구(`internal/tools/` 참고):

| 도구           | 용도                                         |
| -------------- | -------------------------------------------- |
| `bash`         | 작업 디렉터리에서 셸 명령어 실행             |
| `read`         | 파일 읽기                                    |
| `write`        | 파일 쓰기                                    |
| `edit`         | 파일의 특정 부분 수정                        |
| `grep`         | 여러 파일에서 정규식 검색                    |
| `find`         | 파일 패턴 검색 (fd)                          |
| `ls`           | 디렉터리 목록                                |
| `agent_spawn`  | 격리된 서브 에이전트 작업 시작 (비동기)      |
| `agent_wait`   | 작업을 기다림, 짧은 요약만 반환              |

서브 에이전트 기록은 `~/.phi/jobs/<id>/` 아래에 저장되며, 상위 컨텍스트에는
**들어가지 않습니다**. 기다림/작업 요약만 들어갑니다.

빠른 검색 도구(`fd`, `ripgrep`)가 없으면 처음 시작할 때 `~/.phi/bin`으로 내려받습니다.

소스 트리 구조는 [프로젝트 구조](doc/project-layout.md)를 참고하세요.

개발 환경 설정, 코드 스타일, 커밋 규칙은 [CONTRIBUTING.md](CONTRIBUTING.md)를 참고하세요.
