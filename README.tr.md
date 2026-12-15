<p align="center">
  <img src="assets/pixel-text-PHI.png" alt="phi" width="220" style="image-rendering: pixelated; image-rendering: crisp-edges;">
</p>
<p align="center">Terminaliniz için hafif ve yüksek performanslı bir AI kodlama ajanı.</p>

<p align="center">
  <a href="https://usephiagent.com/"><img alt="Belgeler" src="https://img.shields.io/badge/docs-58A6FF?style=flat&colorA=222222&colorB=58A6FF" /></a>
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
  <sub>15 MB · ~31 ms · alt ajanlar · çapalı esnek düzenlemeler · aşamalı MCP · PXB uzantıları · yerel diff inceleme ve kod seçimi · OpenAI / Anthropic / Gemini</sub>
</p>

![phi karşılama ekranı](assets/phi.png)

![phi TUI](assets/image.png)

---

### Kurulum

En son sürümü kurun (macOS / Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.sh | bash
```

Windows (PowerShell 5.1+):

```powershell
irm https://raw.githubusercontent.com/pulseaiclub/phi/main/scripts/install.ps1 | iex
```

Kaynaktan derleyin (Go 1.26.3+, bkz. `go.mod`):

```sh
make build          # ./phi üretir
make install        # derler ve $GOBIN içine kurar
```

### İlk çalıştırma

Bir model seçmek için yapılandırma düzenleyicisini açın — `~/.phi` düzenini
oluşturur ve `~/.phi/config.yaml` dosyasını yazar:

```sh
phi config
```

Tek seferlik bir çalıştırma için ortam değişkenlerini ayarlayıp TUI'yi başlatın:

```sh
export PHI_MODEL=gpt-4o
export PHI_API_KEY=sk-...
phi
```

### Neler var

- **Küçük ve hızlı** — ~15 MB statik ikili, ilk kareye ~31 ms, yalnızca sistem
  kütüphaneleri (Node / Electron / Python yok). Sayılar ve yöntem:
  [performans kaydı](https://usephiagent.com/docs/performance/).
- **Küçük bir araç seti** — `read`, `write`, `edit`, `bash`, `grep`, `find`,
  `ls`. MCP sunucuları ve beceriler `mcp://` ve `skills://` URL'leri olarak
  üstte durur, böylece modelin araç listesi kısa kalır. Bkz.
  [araçlar](https://usephiagent.com/docs/tools/).
- **Alt ajanlar** — izole `explore` / `review` / `worker` işleri; dökümleri ana
  bağlama girmez.
- **Bağlamı öldürmeyen MCP** — 100 sunucu yapılandırın, birini çağırana kadar
  neredeyse hiç şema token'ı harcamayın.
- **PXB uzantıları** — Go, Rust veya TypeScript ile yazılan yerel ikililer.
- **TUI içinde inceleme** — `/diff` ile git incelemesi ve satır notları, `/code`
  ile kaynak ve Mermaid görünümü ve `path:12-18` referansları.

### Belgeler

Tam belgeler **[usephiagent.com](https://usephiagent.com/docs/getting-started/)** adresinde.

| Konu | Sayfa |
| --- | --- |
| Kurulum, model seçimi, ilk ajan döngüsü | [Başlarken](https://usephiagent.com/docs/getting-started/) |
| `config.yaml`, ortam değişkenleri, çalışma alanı düzeni | [Yapılandırma](https://usephiagent.com/docs/configuration/) |
| TUI, kısayollar, eğik çizgi ve CLI komutları, temalar | [Etkileşimli mod](https://usephiagent.com/docs/tui/) |
| Oturumlar: listeleme, sürdürme, çatallama, sıkıştırma | [Oturumlar](https://usephiagent.com/docs/sessions/) |
| `phi run` bayrakları ve çıkış kodları | [Başsız mod](https://usephiagent.com/docs/headless/) |
| Yerleşik araç seti | [Araçlar](https://usephiagent.com/docs/tools/) |
| İzole `explore` / `review` / `worker` işleri | [Alt ajanlar](https://usephiagent.com/docs/subagents/) |
| Yeniden kullanılabilir `SKILL.md` yordamları | [Beceriler](https://usephiagent.com/docs/skills/) |
| PXB yerel ikilileri (Go / Rust / TypeScript) | [Uzantılar](https://usephiagent.com/docs/extensions/) |
| `mcp://` URL'leri üzerinden MCP sunucuları | [MCP](https://usephiagent.com/docs/mcp/) |
| Boyut, derleme ve önbellek sayıları | [Performans kaydı](https://usephiagent.com/docs/performance/) |

Kaynak düzeni: [doc/project-layout.md](doc/project-layout.md).

### Katkıda bulunma

Geliştirme ortamı, kod stili ve commit kuralları için
[CONTRIBUTING.md](CONTRIBUTING.md) dosyasına bakın.

### Sponsorlar

phi'ye sponsor olmak ister misiniz? <a href="mailto:zhengel2022@163.com">zhengel2022@163.com</a> adresinden ulaşın.

---

**Topluluğa katılın** [Discord](https://discord.gg/UnyHB3tvRk) · [Belgeler](https://usephiagent.com/) · [Blog](https://usephiagent.com/blog/)
