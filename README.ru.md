<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">Лёгкий и быстрый ИИ-агент для программирования в терминале.</p>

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
  <sub>15 МБ · ~31 мс · дочерние агенты · правки по текстовым привязкам с нечётким совпадением · загрузка схем MCP по запросу · расширения PXB · просмотр изменений и выделение кода · OpenAI / Anthropic / Gemini</sub>
</p>

![Приветственный экран phi](assets/phi.png)

![Терминальный интерфейс phi](assets/image.png)

---

### Установка

Установите последнюю версию (macOS / Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows (PowerShell 5.1+):

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

Сборка из исходников (Go 1.26.3+, см. `go.mod`):

```sh
make build          # produces ./phi
make install        # build and install into $GOBIN
```

### Первый запуск

Откройте редактор настроек и выберите модель: он создаст каталоги в `~/.phi` и
запишет настройки в `~/.phi/config.yaml`:

```sh
phi config
```

Для разового запуска можно задать переменные окружения, а затем запустить
терминальный интерфейс:

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
phi
```

### Что внутри

- **Малый и быстрый** — статический бинарник ~15 МБ, ~31 мс до первого кадра,
  только системные библиотеки (без Node / Electron / Python). Цифры и методика —
  в [журнале производительности](https://usephiagent.com/docs/performance/).
- **Небольшой набор инструментов** — `read`, `write`, `edit`, `bash`, `grep`,
  `find`, `ls`. Серверы MCP и навыки подключаются сверху как URL `mcp://` и
  `skills://`, поэтому список инструментов модели остаётся коротким. См.
  [инструменты](https://usephiagent.com/docs/tools/).
- **Дочерние агенты** — изолированные задачи `explore` / `review` / `worker`,
  журналы которых не попадают в родительский контекст.
- **MCP без смерти контекста** — настройте 100 серверов и почти не тратьте
  токены на схемы, пока не вызовете инструмент.
- **Расширения PXB** — нативные бинарники на Go, Rust или TypeScript.
- **Разбор прямо в TUI** — `/diff` для git-ревью с построчными заметками,
  `/code` для просмотра исходников и Mermaid со ссылками `path:12-18`.

### Документация

Полная документация — на **[usephiagent.com](https://usephiagent.com/docs/getting-started/)**.

| Тема | Страница |
| --- | --- |
| Установка, выбор модели, первый цикл агента | [Начало работы](https://usephiagent.com/docs/getting-started/) |
| `config.yaml`, переменные окружения, структура каталогов | [Настройка](https://usephiagent.com/docs/configuration/) |
| TUI, горячие клавиши, слэш- и CLI-команды, темы | [Интерактивный режим](https://usephiagent.com/docs/tui/) |
| Сессии: список, продолжение, форк, сжатие | [Сессии](https://usephiagent.com/docs/sessions/) |
| Флаги и коды выхода `phi run` | [Работа без интерфейса](https://usephiagent.com/docs/headless/) |
| Встроенный набор инструментов | [Инструменты](https://usephiagent.com/docs/tools/) |
| Изолированные задачи `explore` / `review` / `worker` | [Дочерние агенты](https://usephiagent.com/docs/subagents/) |
| Переиспользуемые процедуры `SKILL.md` | [Навыки](https://usephiagent.com/docs/skills/) |
| Нативные бинарники PXB (Go / Rust / TypeScript) | [Расширения](https://usephiagent.com/docs/extensions/) |
| Серверы MCP через URL `mcp://` | [MCP](https://usephiagent.com/docs/mcp/) |
| Размер, сборка и кэш | [Журнал производительности](https://usephiagent.com/docs/performance/) |

Структура исходников: [doc/project-layout.md](doc/project-layout.md).

### Участие

Настройка окружения разработки, стиль кода и правила коммитов — в
[CONTRIBUTING.md](CONTRIBUTING.md).

### Спонсоры

Хотите стать спонсором phi? Напишите на <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a>.

---

**Присоединяйтесь** [Discord](https://discord.gg/UnyHB3tvRk) · [Документация](https://usephiagent.com/) · [Блог](https://usephiagent.com/blog/)
