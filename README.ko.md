<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">터미널에서 쓰는 가볍고 빠른 AI 코딩 에이전트.</p>

<p align="center">
  <a href="https://usephiagent.com/"><img alt="문서" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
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
  <sub>15 MB · ~31 ms · 서브 에이전트 · 앵커 기반 느슨한 편집 · 점진적 MCP · PXB 확장 기능 · 네이티브 diff 리뷰와 코드 선택 · OpenAI / Anthropic / Gemini</sub>
</p>

![phi 시작 화면](assets/phi.png)

![phi TUI](assets/image.png)

---

### 설치

최신 릴리스 설치 (macOS / Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows (PowerShell 5.1 이상):

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

소스에서 직접 빌드 (Go 1.26.3 이상, `go.mod` 참고):

```sh
make build          # produces ./phi
make install        # build and install into $GOBIN
```

### 첫 실행

설정 편집기를 열어 모델을 고릅니다. 이때 `~/.phi` 구조가 만들어지고
`~/.phi/config.yaml`이 작성됩니다:

```sh
phi config
```

한 번만 실행할 때는 환경 변수를 설정한 뒤 TUI를 시작합니다:

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
phi
```

### 무엇이 들어 있나

- **작고 빠름** — 약 15 MB 정적 바이너리, 첫 프레임까지 약 31 ms, 시스템 라이브러리만 사용
  (Node / Electron / Python 없음). 수치와 측정 방법은
  [성능 기록](https://usephiagent.com/docs/performance/) 참고.
- **작은 도구 집합** — `read`, `write`, `edit`, `bash`, `grep`, `find`, `ls`.
  MCP 서버와 스킬은 `mcp://`, `skills://` URL로 그 위에 얹히므로 모델의 도구
  목록은 짧게 유지됩니다. [도구](https://usephiagent.com/docs/tools/) 참고.
- **서브 에이전트** — 격리된 `explore` / `review` / `worker` 작업. 기록은 부모
  컨텍스트에 들어가지 않습니다.
- **컨텍스트를 망가뜨리지 않는 MCP** — 서버 100개를 설정해도 실제로 호출하기 전까지
  schema 토큰을 거의 쓰지 않습니다.
- **PXB 확장 기능** — Go, Rust, TypeScript로 작성하는 네이티브 바이너리.
- **TUI 내 리뷰** — `/diff`로 git을 리뷰하고 줄 단위 메모를 남기며, `/code`로 소스와
  Mermaid를 보고 `path:12-18` 참조를 만듭니다.

### 문서

전체 문서는 **[usephiagent.com](https://usephiagent.com/docs/getting-started/)** 에 있습니다.

| 주제 | 페이지 |
| --- | --- |
| 설치, 모델 선택, 첫 에이전트 루프 | [시작하기](https://usephiagent.com/docs/getting-started/) |
| `config.yaml`, 환경 변수, 워크스페이스 구조 | [설정](https://usephiagent.com/docs/configuration/) |
| TUI, 단축키, 슬래시·CLI 명령, 테마 | [대화형 모드](https://usephiagent.com/docs/tui/) |
| 세션: 목록, 재개, 포크, 압축 | [세션](https://usephiagent.com/docs/sessions/) |
| `phi run` 플래그와 종료 코드 | [헤드리스 모드](https://usephiagent.com/docs/headless/) |
| 내장 도구 집합 | [도구](https://usephiagent.com/docs/tools/) |
| 격리된 `explore` / `review` / `worker` 작업 | [서브 에이전트](https://usephiagent.com/docs/subagents/) |
| 재사용 가능한 `SKILL.md` 절차 | [스킬](https://usephiagent.com/docs/skills/) |
| PXB 네이티브 바이너리 (Go / Rust / TypeScript) | [확장 기능](https://usephiagent.com/docs/extensions/) |
| `mcp://` URL로 쓰는 MCP 서버 | [MCP](https://usephiagent.com/docs/mcp/) |
| 크기, 빌드, 캐시 수치 | [성능 기록](https://usephiagent.com/docs/performance/) |

소스 구조: [doc/project-layout.md](doc/project-layout.md).

### 기여

개발 환경, 코드 스타일, 커밋 규칙은 [CONTRIBUTING.md](CONTRIBUTING.md)를 참고하세요.

### 스폰서

phi 후원에 관심이 있으신가요? <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a>으로 연락해 주세요.

---

**커뮤니티 참여** [Discord](https://discord.gg/UnyHB3tvRk) · [문서](https://usephiagent.com/) · [블로그](https://usephiagent.com/blog/)
