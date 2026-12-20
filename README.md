<p align="center">
  <img src="assets/logo.png" width="112" alt="KalyxDNS">
</p>

<h1 align="center">KalyxDNS</h1>

<p align="center">
  <a href="#english"><strong>English</strong></a> · <a href="#turkce"><strong>Türkçe</strong></a>
</p>

<p align="center">
  <strong>Local DNS proxy, rule engine and control panel for Windows 10/11</strong>
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white">
  <img alt="Platform" src="https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4?logo=windows&logoColor=white">
  <img alt="License" src="https://img.shields.io/badge/License-MIT-34D399">
</p>

<a id="english" name="english"></a>

## English

<p>
KalyxDNS is a local DNS proxy and control panel for Windows 10/11 written in Go. It
listens on <code>127.0.0.1:53</code>, applies priority rules, caches answers with RFC 8767
serve-stale, and forwards queries through an EWMA-scored pool of DoH, DoT and UDP
upstreams with hedged failover. The upstream list starts empty; add your own resolvers
and manage system DNS with safe backup and restore.
</p>

The control panel, tray menu and native dialogs support Turkish and English. KalyxDNS
follows the Windows display language by default; use the **TR | EN** switch in the
control panel to choose a language. The preference is persisted in `settings.language`
(`auto`, `tr`, or `en`) and the tray and dialogs follow it without a restart.

### Install summary

KalyxDNS targets Windows 10/11 x64. Administrator privileges are required for system DNS
takeover, listening on port 53, installing to Program Files and managing the logon task.

1. Download the latest installer from [GitHub Releases](https://github.com/AxonFlix/KalyxDNS/releases/latest);
   the file is named `KalyxDNS-Setup-<version>.exe`. Compare its SHA-256 digest with the
   release's `SHA256SUMS.txt` before you run it.
2. Run the setup with administrator permission. It installs KalyxDNS to
   `C:\Program Files\KalyxDNS`, adds a Start Menu shortcut and registers an uninstall
   entry. The installer is not code-signed, so Windows SmartScreen may show an unknown
   publisher warning.
3. Open KalyxDNS. If you are not an administrator, choose **Yes** to restart through UAC
   or **No** to continue in limited mode. The control panel opens at
   `http://127.0.0.1:19850`.
4. Add your own upstream servers under **Servers → Add Server**. No DNS server is
   preconfigured, and queries return `SERVFAIL` until at least one DoH, DoT or UDP server
   is active.
5. Under **Settings → Windows Integration**, enable **Automatically redirect system DNS**.
   KalyxDNS backs up the original DNS settings, restores them when you choose
   **Quit (Restore DNS)** from the tray, and recovers a pending state on the next launch
   after a crash.
6. While KalyxDNS is hidden in the tray, open the panel by launching KalyxDNS again from
   Windows Search/Start or by choosing **Open Window** from the tray menu.

<p align="center">
  <a href="https://github.com/AxonFlix/KalyxDNS/releases/latest"><strong>Download the Windows installer</strong></a><br>
  <sub>Latest version, SHA-256 and release notes are on GitHub Releases</sub>
</p>

For a longer English overview, see [English Overview](#english-overview).

<a id="turkce" name="turkce"></a>

## Türkçe Dokümantasyon

<p align="center">
  <strong>Windows için yerel DNS proxy, kural motoru ve kontrol paneli</strong><br>
  <a href="https://kalyxdns.com">kalyxdns.com</a> · <code>github.com/AxonFlix/KalyxDNS</code>
</p>

<p align="center">
  <a href="https://github.com/AxonFlix/KalyxDNS/releases/latest"><strong>Windows kurulum paketini indir</strong></a><br>
  <sub>En güncel sürüm, SHA-256 ve sürüm notları GitHub Releases'ta</sub>
</p>

KalyxDNS, Windows 10/11 üzerinde çalışan yerel bir DNS proxy'dir. `127.0.0.1:53`
(isteğe bağlı `[::1]:53`) üzerinde UDP ve TCP dinler; sorguları öncelikli kurallardan,
TTL'e saygılı önbellekten ve EWMA tabanlı otomatik RTT havuzundan geçirir. Upstream
olarak DoH, DoT ve klasik UDP sunucularını destekler. **Hiçbir upstream sunucu
önceden tanımlı değildir**; sunucuları kullanıcı elle ekler. Sistem DNS'i yönlendirmesi,
Program Files kurulumu ve otomatik başlangıç yönetici yetkisi gerektirir. Normal
(yönetici olmayan) açılışta uyarı verilir; kullanıcı UAC ile yeniden başlatmayı seçebilir
veya sınırlı modda devam edebilir. Yönetici olarak açıldığında bu uyarı gösterilmez.

Kontrol paneli, sistem tepsisi menüsü ve yerel pencereler Türkçe ve İngilizce destekler.
Varsayılan olarak Windows görüntüleme dili kullanılır; paneldeki **TR | EN** anahtarıyla
dil seçilebilir. Tercih `settings.language` (`auto`, `tr` veya `en`) alanında saklanır;
tepsi ve pencereler yeniden başlatma gerekmeden bu dili izler.

Arayüz, harici bağımlılık gerektirmeyen gömülü HTML/CSS/JS ve sistem tepsisi
(`getlantern/systray`) ile çalışır. Görsel dil, logosunun camgöbeği-mor çizgileriyle
uyumlu, mat ve nötr bir koyu temadır: parlak gradyanlar, neon efektleri ve şişkin
özet kartları yoktur.

---

## Hızlı Başlangıç

1. Güncel kurulum paketini [GitHub Releases](https://github.com/AxonFlix/KalyxDNS/releases/latest)
   sayfasından indirin; dosya adı `KalyxDNS-Setup-<sürüm>.exe` biçimindedir. Setup yönetici
   izniyle uygulamayı `C:\Program Files\KalyxDNS` altına kurar, Başlat Menüsü kısayolunu
   oluşturur ve kaldırma kaydını ekler. Dilerseniz doğrudan `KalyxDNS.exe` çalıştırıp
   **Durum → Program Files'a Kur** seçeneğini de kullanabilirsiniz.
2. Uygulamayı açın. Yönetici değilseniz **Yönetici izni gerekli** uyarısı çıkar;
   **Evet** UAC ile yönetici olarak yeniden başlatır, **Hayır** sınırlı modda devam
   eder. Yönetici olarak başlatıldığında bu uyarı gösterilmez.
3. Kontrol paneli `http://127.0.0.1:19850` adresinde açılır.
4. **Sunucular → Sunucu Ekle** ile kendi DoH, DoT veya UDP sunucunuzu ekleyin. KalyxDNS
   kutusunda hazır sunucu yoktur; en az bir etkin sunucu ekleyene kadar DNS sorguları
   `SERVFAIL` döner.
5. **Ayarlar → Windows Entegrasyonu** bölümünde **Sistem DNS'ini otomatik yönlendir**
   anahtarını açın. Bu işlem aktif IPv4 bağdaştırıcılarının DNS'ini `127.0.0.1` yapar
   ve özgün ayarları `kalyxdns.state.json` içine kaydeder. Otomatik DNS açıldığında
   **Windows başlangıcında başlat** görevi de otomatik etkinleştirilir; böylece bilgisayar
   her açıldığında uygulama gizli başlar ve DNS yeniden uygulanır.
6. **Windows başlangıcında başlat** görevini ayrıca açıp kapatabilirsiniz; ancak kapatmak
   otomatik DNS'in yeniden açılışta uygulanmasını da engeller.
7. Uygulamayı kapatmak için tepsi simgesindeki **Çıkış (DNS Geri Yükle)** seçeneğini
   kullanın. Sistem DNS'i kapatmadan önce eski değerlerine döndürülür.

Uygulama gizli (tepsi) çalışırken arayüzü açmak için Windows arama/başlat menüsünde
**KalyxDNS** yazıp açın; ikinci başlatma çalışan örneğin paneline bağlanır. Alternatif
olarak tepsi menüsündeki **Pencereyi Aç** seçeneğini kullanın.

Yönetici yetkisi yoksa 53 portu yerine `127.0.0.1:5353` kullanılır; bu yedek adres de
kullanılamıyorsa (örneğin Windows mDNS 5353'ü tutuyorsa) geçici bir loopback portu
seçilir. Bu modlarda sistem DNS yönlendirmesi kullanılamaz. Arayüzdeki uyarı ve
**Yönetici Olarak Yeniden Başlat** düğmesi bu durumu açıklar.

---

## Özellikler

- **Yerel DNS:** UDP + TCP, `127.0.0.1:53` ve isteğe bağlı `[::1]:53`; sınırlı worker
  semaforu ile eşzamanlı sorgu işleme.
- **Güvenli port davranışı:** 53 portu başka bir süreçteyse veya süreç yönetici
  değilse `127.0.0.1:5353` yedeğine geçilir; bu adres de kullanılamıyorsa geçici bir
  loopback portu seçilir. Port sahibi ve neden günlüğe yazılır.
- **Boş sunucu listesi:** İlk kurulumda hiçbir upstream sunucu gelmez; tüm DoH/DoT/UDP
  sunucuları kullanıcı tarafından **Sunucular → Sunucu Ekle** ile tanımlanır.
- **Yönetici uyarısı ve sessiz açılış:** Normal açılışta yönetici uyarısı; yönetici
  açılışında uyarı yok. Task Scheduler oturum açılışında uygulama `--minimized` ile
  gizli başlar; arayüz açılmaz.
- **Arayüzü sonradan açma:** Gizli çalışırken Windows araması/başlat menüsü üzerinden
  ikinci kez başlatmak veya tepsideki **Pencereyi Aç** komutu arayüzü açar.
- **Upstream havuzu:** DoH (HTTP/2, Keep-Alive), DoT (TLS 1.2+) ve UDP (TC bayrağında
  TCP yedeği). Alan adı kullanan upstream'ler yalnızca bootstrap IP'leriyle bağlanır.
- **Auto-RTT:** Periyodik sağlık testleri, EWMA puanı, ardışık hata sonrası devre dışı
  bırakma ve arkadaşça toparlanma.
- **Hedge / failover:** Yavaş sunucuda eşik sonrası sıradaki sağlıklı sunucuyu paralel
  devreye alır; `SERVFAIL/REFUSED/FORMERR/NOTIMP` veya taşıma hatasında hemen geçer.
- **Kural motoru:** Tam eşleşme, `*.alanadi`, joker ve `*`; hedefler Auto-Best, belirli
  sunucu veya Block (`NXDOMAIN` / boş `NOERROR`).
- **Önbellek:** TTL sınırları, LRU, negatif önbellek, RFC 8767 Serve-Stale ve nesil
  koruması.
- **Windows ağ entegrasyonu:** Kayıt defterinden bağdaştırıcı keşfi, `netsh` ile DNS
  uygulama, statik/DHCP geri yükleme ve çökme sonrası kurtarma.
- **Durum ve tanılama:** Dinleyici, yönetici durumu, sistem DNS, port sahibi, kurulum,
  başlangıç görevi ve veri dizini tek ekranda.
- **Kurulum ve yükseltme:** Program Files kopyalama, ortak Başlat Menüsü kısayolu,
  tek tıkla UAC ile yeniden başlatma; GUI başlatmalarında otomatik per-user arama
  kısayolu.
- **Otomatik başlangıç:** Task Scheduler'da `ONLOGON` + `HIGHEST` görevi; eski HKCU Run
  kaydı temizlenir.
- **Tepsi:** Aktif/pasif/uyarı durumuna göre değişen logo; menüden DNS geri yükleme,
  önbellek temizleme, otomatik DNS ve çıkış.
- **Dayanıklı veri dizini:** `%LOCALAPPDATA%\KalyxDNS` açılamazsa önce aynı üst dizindeki
  `KalyxDNS-fallback`, ardından `%TEMP%` altında yalıtılmış geçici bir dizin denenir. Yedek
  dizin modunda ayarların geçici olabileceği belirtilir ve sistem DNS yönlendirmesi güvenlik
  için devre dışı bırakılır.
- **Güvenlik:** Yalnızca loopback API, her çalıştırmada rastgele token, Host kontrolü,
  sıkı CSP (satır içi script/style yok), bilinmeyen JSON alanlarının reddi, günlüklerde ve
  API durum raporlarında kullanıcı yollarının maskelenmesi.

---

## Mimari

### Sorgu akışı

```text
DNS istemcisi (UDP/TCP)
        │
        ▼
Worker semaforu
        │
        ▼
Kural motoru ──► Block kuralı ──► NXDOMAIN / boş NOERROR
        │
        ▼
AAAA filtresi ──► AAAA ise boş NOERROR (FILTER)
        │
        ▼
Önbellek (anahtar: ad + tip + sınıf + DO + rota + filtre)
  ├─ Fresh ──► TTL azaltılarak yanıt (HIT)
  ├─ Stale ──► 30 sn TTL ile yanıt (STALE) + tek uçuşlu yenileme
  └─ Miss  ──► upstream havuzu
                      │
                      ▼
EWMA sıralı adaylar ──► hedge eşiği ──► yedek sunucular
                      │
                      ▼
Yanıt → önbellek → canlı log + metrik → istemci
```

### Klasör yapısı

```text
KalyxDNS/
├─ .github/
│  ├─ workflows/release.yml
│  └─ release-notes/
│     ├─ README.md
│     ├─ summary-template.md
│     ├─ v1.0.0.md
│     └─ v1.1.0.md
├─ cmd/kalyxdns/
│  ├─ main.go                       # CLI, yaşam döngüsü, tepsi, tek örnek kilidi
│  ├─ kalyxdns.manifest             # DPI, asInvoker, Win10/11 uyumluluğu
│  └─ rsrc_windows_amd64.syso       # gömülü ikon + manifest
├─ internal/
│  ├─ activation/                   # ikinci başlatmada çalışan örneğin arayüzünü açma
│  ├─ api/                          # 127.0.0.1 HTTP API + gömülü panel sunucusu
│  ├─ app/                          # servis, ayarlar, kurulum, CRUD, durum
│  ├─ autostart/                    # Task Scheduler logon görevi
│  ├─ cache/                        # TTL/LRU/RFC 8767 önbellek
│  ├─ config/                       # ayar modeli, doğrulama, atomik yazma
│  ├─ datadir/                      # veri dizini çözümleme, yazma testi, güvenli geri dönüş
│  ├─ dnsserver/                    # UDP/TCP dinleyici + sorgu hattı
│  ├─ elevate/                      # ShellExecute "runas" ile yeniden başlatma
│  ├─ i18n/                         # dil çözümleme + tepsi/dialog sözlüğü
│  ├─ install/                      # Program Files kopyalama + .lnk (COM)
│  ├─ logstore/                     # canlı log halka tamponu
│  ├─ privacy/                      # kullanıcı/sistem yolu maskeleme
│  ├─ router/                       # öncelikli kural motoru
│  ├─ singleinstance/               # veri dizini başına named mutex
│  ├─ tray/                         # sistem tepsisi
│  ├─ upstream/                     # DoH/DoT/UDP istemcileri + EWMA havuzu
│  ├─ winmsg/                       # Windows mesaj kutuları
│  └─ winnet/                       # bağdaştırıcı keşfi, netsh, state, port sahibi
├─ assets/
│  ├─ logo-source.png               # sağlanan kaynak logo
│  ├─ logo.png                      # şeffaf 512x512 marka
│  ├─ logo.ico                      # 16..256 px uygulama/favicon ikonu
│  ├─ tray-active.ico
│  ├─ tray-passive.ico
│  ├─ tray-warning.ico
│  └─ assets.go                     # go:embed
├─ ui/
│  ├─ ui.go
│  └─ static/                       # index.html, i18n.js, app.js, styles.css
├─ installer/
│  └─ KalyxDNS.nsi                  # NSIS 3.x kurulum paketi (UTF-8 BOM)
├─ web/
│  ├─ index.html                    # Türkçe statik tanıtım/indirme sayfası
│  ├─ en/index.html                 # İngilizce statik tanıtım/indirme sayfası
│  ├─ styles.css
│  ├─ app.js
│  ├─ sitemap.xml                   # arama motoru site haritası
│  ├─ robots.txt
│  ├─ favicon.ico
│  └─ assets/logo.png
├─ tools/
│  ├─ generate_logo.py             # marka varlıklarını üretir
│  ├─ build_installer.ps1          # Go + NSIS derleme ve SHA-256 akışı
│  ├─ render_release_notes.ps1     # sabit özet + sürüm notlarını birleştirir
│  ├─ update_site_release.ps1      # site sürüm/SHA alanlarını günceller
│  └─ logo-preview.png
├─ vercel.json                      # Vercel statik yapılandırması
├─ go.mod / go.sum
├─ LICENSE
├─ README.md
└─ KalyxDNS.exe                     # derlenmiş Windows x64 çıktısı (Git dışı)
```

### Bileşenler

| Paket | Sorumluluk |
|---|---|
| `internal/dnsserver` | UDP/TCP bağlama, birincil/yedek port seçimi, düşük portlarda yönetici denetimi, worker semaforu, kural/filtre/önbellek/upstream hattı, truncate davranışı, metrikler |
| `internal/upstream` | Bootstrap ile DoH/DoT/UDP istemcileri, sağlık testleri, EWMA, hedge ve devre dışı bırakma |
| `internal/cache` | TTL kırpma/azaltma, LRU, negatif önbellek, serve-stale, nesil koruması |
| `internal/router` | Desen normalizasyonu (IDNA dahil), derleme, öncelikli eşleşme |
| `internal/winnet` | Kayıt defterinden keşif, `netsh` uygulama/geri alma, iki fazlı durum dosyası, port sahibi tespiti |
| `internal/datadir` | Birincil/kardeş/geçici veri dizini denemesi, gerçek yazma testi, gizlilik-maskeli hata raporu |
| `internal/privacy` | Kullanıcı profili, `%LOCALAPPDATA%`, `%TEMP%` ve sistem köklerini raporlarda etiketleme |
| `internal/install` | Program Files'a atomik kopyalama, Başlat Menüsü `.lnk` dosyasını COM ile oluşturma |
| `internal/elevate` | UAC ile aynı veri dizinini kullanan yeni süreç için komut satırı ve ShellExecute başlatması |
| `internal/autostart` | Task Scheduler logon görevi oluşturma/silme, eski Run kaydı temizliği |
| `internal/app` | Servis yaşam döngüsü, ayarlar, CRUD, kurulum, yükseltme, sistem DNS |
| `internal/api` | Gömülü panel, token/Host/CSP güvenliği, JSON API |
| `internal/tray` | Tepsi simgesi durumları, menü ve oturum kapanışı kancası |

### Neden Wails değil?

Arayüz, Wails/Node/WebView2 derleme hattı olmadan tek dosyalık bir çıktı üretmek için
saf Go + gömülü Web UI + sistem tepsisi yaklaşımını kullanır. "Pencereyi Aç" Edge/Chrome
uygulama modunda (adres çubuğu olmadan) izole bir profil açar; uygun tarayıcı yoksa
varsayılan tarayıcıya düşer.

---

## Kurulum ve Derleme

### Gereksinimler

- Windows 10 veya Windows 11 (x64)
- Go 1.26 veya üzeri (bu sürüm Go 1.27.5 ile test edildi)
- Yönetici yetkisi (sistem DNS yönlendirmesi, düşük portlar, Program Files kurulumu ve
  Task Scheduler görevi için)
- İsteğe bağlı: Edge veya Chrome (uygulama modu penceresi)
- Yalnızca ikon kaynağını yeniden üretmek için `rsrc`
- Yalnızca logoyu yeniden üretmek için Python + Pillow + numpy
- Yalnızca setup paketini yeniden derlemek için NSIS 3.x (`makensis`)

### Derleme

```powershell
git clone https://github.com/AxonFlix/KalyxDNS.git
cd KalyxDNS
go mod download
go test ./...

# GUI alt sistemli nihai çıktı
go build -trimpath -ldflags "-s -w -H=windowsgui" -o KalyxDNS.exe ./cmd/kalyxdns
```

Konsol çıktısıyla hata ayıklamak için `-H=windowsgui` olmadan derleyin:

```powershell
go build -trimpath -ldflags "-s -w" -o KalyxDNS-console.exe ./cmd/kalyxdns
```

`cmd/kalyxdns/rsrc_windows_amd64.syso` dosyası uygulama ikonunu ve DPI manifestini
(`PerMonitorV2`, `asInvoker`, Win10/11 uyumluluğu) içerir. İkonu veya manifesti
değiştirdikten sonra yeniden üretin:

```powershell
go install github.com/akavel/rsrc@latest
cd cmd\kalyxdns
rsrc -manifest kalyxdns.manifest -ico ..\..\assets\logo.ico -arch amd64 -o rsrc_windows_amd64.syso
```

Logo kaynağını yeniden işlemek için:

```powershell
python tools/generate_logo.py
```

Bu komut `assets/logo-source.png` dosyasını okur; beyaz zemini şeffafa çevirir, markayı
kırpar ve `logo.png`, `logo.ico` ile üç tepsi ikonu varyantını üretir. Pillow ve numpy
gerekir.

### Kurulum paketi (NSIS)

Kurulum paketleri GitHub Releases sayfasında `KalyxDNS-Setup-<sürüm>.exe` adıyla
yayınlanır. Release otomasyonu her sürüm için ayrıca sabit adlı `KalyxDNS-Setup.exe`
kopyasını, taşınabilir `KalyxDNS-<sürüm>.exe` dosyasını ve `SHA256SUMS.txt` dosyasını
üretir.

Setup yönetici izni ister; uygulamayı `C:\Program Files\KalyxDNS` altına kopyalar, ortak
Başlat Menüsü kısayolunu oluşturur, isteğe bağlı masaüstü kısayolu sunar ve Uygulamalar
ve özellikler kaydı ekler. Kaldırıcı uygulama dosyalarını, kısayolları, kayıt defteri
girdilerini ve varsa `KalyxDNS` Task Scheduler görevini temizler;
`%LOCALAPPDATA%\KalyxDNS` altındaki kullanıcı verilerini silmez. Kaldırmadan önce
uygulamayı tepsi menüsündeki **Çıkış (DNS Geri Yükle)** ile kapatın.

Kurulum paketi kod imzalı değildir. SmartScreen bilinmeyen yayıncı uyarabildiği için
SHA-256 doğrulaması önerilir.

Yerel derleme için Go ve NSIS 3.x gerekir; betik NSIS'i PATH'te veya
`.tools\nsis\nsis-3.11\makensis.exe` altında arar. Eksikse `-DownloadNsis` ile indirir.
Sürüm etiketiyle uyumlu çıktı üretmek için:

```powershell
powershell -ExecutionPolicy Bypass -File tools\build_installer.ps1 -Version 1.1.0
```

Betik `dist\` altında `KalyxDNS-Setup-1.1.0.exe`, `KalyxDNS-Setup.exe`,
`KalyxDNS-1.1.0.exe` ve `SHA256SUMS.txt` dosyalarını üretir. NSIS betiği UTF-8 BOM ile
kaydedilmelidir; aksi halde Türkçe metinler yanlış kodlanır.

### Sürüm yayınlama (GitHub Actions)

Bir sürüm yayınlamak için:

1. `.github/release-notes/v<X.Y.Z>.md` dosyasını
   [release notes rehberine](.github/release-notes/README.md) uygun biçimde oluşturun.
2. `v<X.Y.Z>` biçiminde bir tag oluşturup push edin.

`.github/workflows/release.yml` bu tag ile tetiklenir; testleri ve Go derlemesini yapar,
NSIS setup paketini üretir, SHA-256 özetini hesaplar, iki dilli release notlarını
`.github/release-notes/summary-template.md` ve ilgili sürüm dosyasından oluşturur ve
GitHub Release'e tüm dosyaları yükler. Release notlarının üst özet bloğu; logo, başlık,
site/GitHub bağlantıları, Go 1.26+, Windows 10/11 ve MIT rozetleri, kurulum bağlantısı,
güncel dosya adı/boyut/SHA-256 bilgisi ve kısa tanıtım paragraflarıyla sabit kalır.
Altında yalnızca `### Neler Yeni (TR)` ve `### What's New (EN)` başlıkları yer alır.
Workflow kök `README.md` dosyasını release notu olarak kullanmaz.

Yayınlanacak sürüm numarası `internal/app.Version`, kurulum paketi `-Version` parametresi
ve push edilen `vX.Y.Z` tag'i ile aynı olmalıdır; sürüm artırıldığında bu üç değer birlikte
güncellenmelidir.
Workflow, release sonrasında `web/index.html` ve `web/en/index.html` içindeki sürüm,
dosya adı, boyut, SHA-256, doğrulama komutu, GitHub indirme bağlantıları ve JSON-LD
`softwareVersion`/`downloadUrl` alanlarını günceller; bu değişikliği `main` dalına bot
commit'iyle push eder. Vercel Git entegrasyonu varsa site yeniden yayınlanır. `main`
dalında workflow bot commit'lerine izin verilmesi gerekir.

### İndirme sitesi (Vercel)

Statik sayfa kaynakları `web/` altındadır: `index.html`, `en/index.html`, `styles.css`,
`app.js`, `assets/logo.png`, `favicon.ico`, `sitemap.xml` ve `robots.txt`. Kök dizindeki
`vercel.json`, çerçeve tespitini ve derleme adımını kapatır; çıktı dizinini `web` olarak
verir. Vercel projesi depo kökünden içe aktarıldığında ek ayar gerekmeden `/` ve `/en/`
adreslerinde yayınlanır; iki sayfa dil değiştirici, canonical ve `hreflang` bağlantılarıyla
birbirine işaret eder.

- İndirme bağlantıları her sürümde ilgili GitHub Release asset'ine güncellenir; sayfa
  güncel sürüm, dosya adı, boyut, SHA-256, PowerShell doğrulama komutu ve GitHub Releases
  bağlantısını gösterir.
- `web/sitemap.xml`, `https://kalyxdns.com/` ve `https://kalyxdns.com/en/` adreslerini
  `tr`/`en`/`x-default` alternatifleriyle listeler; `web/robots.txt` bu sitemap'e bağlantı
  verir.
- Sayfa çerez, izleme, harici yazı tipi veya üçüncü taraf komut dosyası yüklemez; tüm
  varlıklar depodadır. GitHub bağlantıları dışarıya gider.

### Neden manifestte `requireAdministrator` yok?

UAC yükseltmesi uygulamanın tamamına değil, yalnızca ayrıcalık gerektiren işlemlere
uygulanır:

- 1024 altındaki portlara bağlanma (ör. 53)
- Windows ağ bağdaştırıcısı DNS ayarlarını değiştirme/geri yükleme
- `Program Files` altına kurulum
- Task Scheduler logon görevi oluşturma/silme

Bu işlemler çalışma zamanında denetlenir. Uygulama yetkisiz başlatılırsa arayüz açılır,
durum açıkça gösterilir ve **Yönetici Olarak Yeniden Başlat** düğmesi UAC ile yükseltilmiş
bir kopya başlatır. Böylece kullanıcı yalnızca durumu görmek veya sunucu/kural düzenlemek
için bile yönetici olmak zorunda kalmaz; `requireAdministrator` manifesti ise uygulamayı
tamamen açılamaz hale getirirdi. Manifest bilinçli olarak `asInvoker`'dır.

---

## Çalıştırma

```powershell
# Normal kullanım
.\KalyxDNS.exe

# Tepside gizli başlat
.\KalyxDNS.exe --minimized

# Masaüstü oturumu olmadan DNS + kontrol paneli (otomasyon/test)
.\KalyxDNS.exe --no-tray --minimized --listen 127.0.0.1:15353 --api-port 19850
```

### Komut satırı bayrakları

| Bayrak | Açıklama |
|---|---|
| `--listen adres:port` | Birincil DNS adresi (varsayılan `127.0.0.1:53`); yalnızca bu çalıştırma için. Loopback zorunludur. |
| `--fallback-listen adres:port` | Yedek DNS adresi (varsayılan `127.0.0.1:5353`). |
| `--api-port port` | Kontrol paneli portu (varsayılan `19850`; 1024–65535). Doluysa sıradaki 20 port denenir. |
| `--data-dir dizin` | Ayar, günlük, durum ve UI profili dizini; varsayılan `%LOCALAPPDATA%\KalyxDNS`. Bayrak verilmezse `KALYXDNS_DATA_DIR` kullanılır. |
| `--no-tray` | Tepsi ve otomatik pencere olmadan başlat; Ctrl+C veya `--run-seconds` ile kapanır. |
| `--minimized` | Pencereyi açmadan tepside başlat. |
| `--no-ipv6` | `[::1]` dinleyicisini bu çalıştırmada kapatır. |
| `--run-seconds N` | N saniye sonra düzgün kapanış başlatır (test/otomasyon). |
| `--wait-for-lock süre` | Tek örnek kilidi için en fazla bu süre bekler; UAC ile yeniden başlatmada kullanılır. |
| `--version` | Sürümü yazdırır. |
| `--help` | Bayrak yardımını gösterir. |

Ortam değişkenleri: `KALYXDNS_DATA_DIR` veri dizinini değiştirir; `KALYXDNS_NO_DIALOG=1`,
GUI modunda hata mesaj kutularını bastırır.

### Veri dizini

| Yol | Açıklama |
|---|---|
| `%LOCALAPPDATA%\KalyxDNS\kalyxdns.config.json` | Sunucular, kurallar, ayarlar, ağ yapılandırması |
| `%LOCALAPPDATA%\KalyxDNS\kalyxdns.state.json` | Sistem DNS yönlendirmesi sırasındaki bağdaştırıcı anlık görüntüleri |
| `%LOCALAPPDATA%\KalyxDNS\kalyxdns.log` | 5 MiB'da `kalyxdns.log.1` olarak döndürülen uygulama günlüğü |
| `%LOCALAPPDATA%\KalyxDNS\ui-profile\` | Edge/Chrome uygulama modu profili |

Kurulum dizini `C:\Program Files\KalyxDNS` olsa da ayarlar kullanıcı verisinde kalır;
yükseltme veya kaldırma ayarlarınızı silmez. `--data-dir` veya `KALYXDNS_DATA_DIR` ile farklı
bir dizin kullanılabilir. Dosya yolları panelde ve `/api/state` yanıtında
`%LOCALAPPDATA%`, `%TEMP%`, `%USERPROFILE%` gibi ortam etiketleriyle gösterilir.

**Veri dizini açılamazsa** KalyxDNS sırasıyla şunları dener:

1. İstenen dizin (varsayılan `%LOCALAPPDATA%\KalyxDNS`).
2. Aynı üst dizindeki kalıcı alternatif: `%LOCALAPPDATA%\KalyxDNS-fallback` (özel
   `--data-dir` için `<dizin>-fallback`).
3. `%TEMP%\KalyxDNS-<kısa-kimlik>` altında yalıtılmış geçici dizin.

Her aday gerçek bir dosya oluşturma/silme testiyle doğrulanır. Kalıcı/geçici alternatif
kullanılıyorsa arayüzde uyarı, **Ayarlar → Güvenlik ve Tanılama** bölümünde denenen her konum
ve nedeni adım adım gösterilir. Veri dizini yedek konumdayken **sistem DNS yönlendirmesi
güvenlik için devre dışıdır**; geçici dizin ayarları kalıcı olmayabilir. **Yönetici Olarak
Yeniden Başlat**, geçici yedeği kalıcı hale getirmez; yeni süreç orijinal birincil dizini
yeniden dener. Tüm adaylar başarısız olursa ayrıntılı, maskeli bir hata penceresi açılır.

---

## Kalıcı Kurulum, Yönetici Yetkisi ve Otomatik Başlangıç

### Program Files kurulumu

**Durum** veya **Ayarlar → Windows Entegrasyonu** bölümündeki **Program Files'a Kur**
düğmesi yönetici süreçte:

1. Çalışan `KalyxDNS.exe` dosyasını `C:\Program Files\KalyxDNS\KalyxDNS.exe` konumuna
   geçici dosya üzerinden atomik olarak kopyalar.
2. `%ProgramData%\Microsoft\Windows\Start Menu\Programs\KalyxDNS.lnk` kısayolunu
   oluşturur. Kısayol, kabuk nesnesi doğrudan COM (`WScript.Shell`) ile yazılır; gizli
   PowerShell süreci başlatılmaz.
3. Otomatik başlangıç tercihi açıksa görevi yeni kurulan yola göre günceller.
4. Daha önce oluşturulmuş per-user `KalyxDNS.lnk` kısayolunu kaldırır; tek giriş noktası
   ortak kısayol olur.

Program Files kurulumu yapılmadan da uygulama GUI olarak başlatıldığında, ortak kısayol
yoksa `%APPDATA%\Microsoft\Windows\Start Menu\Programs\KalyxDNS.lnk` otomatik
oluşturulur/güncellenir. Böylece uygulama çalışırken veya gizli başladığında Windows
arama/başlat menüsünde **KalyxDNS** yazarak panel açılabilir. Bu kısayol `--no-tray`
(headless) test/otomasyon çalıştırmalarında oluşturulmaz.

Kurulumdan sonra çalışan süreç kaynak dizinden çalışmaya devam eder. Program Files
kopyasını kullanmak için uygulamayı kapatıp kısayoldan veya kurulu dosyadan başlatın.
Düğme, kurulu kopya zaten güncel süreçten çalışıyorsa gizlenir.

### Yönetici olarak yeniden başlatma

Yetkisiz bir oturumda üstte şu uyarı görünür:

> **Sistem DNS yönlendirmesi yönetici izni gerektirir.** 53 portu ve ağ bağdaştırıcısı
> ayarları için KalyxDNS'i yönetici olarak yeniden başlatın.

Normal (yönetici olmayan) bir açılışta ayrıca yerel bir uyarı penceresi gösterilir:
**Yönetici olarak yeniden başlatılsın mı?** **Evet** UAC ile yeni bir yönetici süreç
başlatır ve mevcut süreç çıkar; **Hayır** sınırlı modda devam eder. Yalnızca başlatma
bayrakları (`--listen`, `--fallback-listen`, `--api-port`, `--no-ipv6`, `--run-seconds`)
UAC sonrasına korunur. Task Scheduler'ın `--minimized` başlatması, `--no-tray` veya
`KALYXDNS_NO_DIALOG=1` bu uyarıyı göstermez; böylece oturum açılışı ve otomasyon bloke
olmaz.

**Yönetici Olarak Yeniden Başlat** düğmesi aynı yürütülebilir dosyayı aynı veri diziniyle
`runas` üzerinden başlatır. Yeni süreç, eski süreç tek örnek kilidini bırakana kadar
(`--wait-for-lock`) bekler; eski süreç API'yi kapatır, sistem DNS'ini geri yükler ve
çıkar. UAC istemini iptal ederseniz çalışan uygulama kapanmaz, hata mesajı gösterilir.

### Task Scheduler ile otomatik başlangıç

**Windows başlangıcında başlat** anahtarı, yönetici süreçte `schtasks` üzerinden görev
oluşturur:

- Görev adı: `KalyxDNS`
- Tetikleyici: oturum açılışı (`ONLOGON`)
- Çalıştırma düzeyi: `HIGHEST` (UAC istemi olmadan yükseltilmiş çalışır)
- Eylem: kurulu `KalyxDNS.exe` (yoksa çalışan dosya) `--minimized`
- Eski sürümlerden kalan `HKCU\...\Run\KalyxDNS` kaydı temizlenir.

**Sistem DNS'ini otomatik yönlendir** açıldığında, DNS'in her açılışta yeniden
uygulanması için bu başlangıç görevi otomatik olarak etkinleştirilir. Görev `--minimized`
ile çalışır: oturum açılışında arayüz penceresi açılmaz, yalnızca tepsi simgesi gelir.
Arayüzü açmak için Windows araması/başlat menüsünde **KalyxDNS** yazıp ikinci kez
başlatın (çalışan örneğin paneli açılır) veya tepsi menüsündeki **Pencereyi Aç**'ı
kullanın. Başarısız bir otomatik başlatma tercihi kalıcı olarak yazılmaz; hata
**Başlangıç ayarı** şeridinde gösterilir.

Anahtar yalnızca yönetici yetkisiyle kullanılabilir. Yetkisiz oturumda devre dışıdır;
tercih açıksa hata durumu açıkça gösterilir ve yönetici olarak yeniden başlatma
önerilir. Görevin hedefi, **Kurulum** durumuna göre otomatik seçilir: Program Files
kopyası varsa o, yoksa şu anda çalışan yürütülebilir dosya kullanılır.

---

## Arayüz

Arayüz sade, mat koyu yüzeylerden (`#0c0f14`, `#12161f`, `#181d28`), 1 px sınırlardan ve
yüksek okunabilirli metinlerden oluşur. Mor/eflatun gradyan, neon gölge veya her sekmede
tekrarlanan özet kartı yoktur. Sol menüde yalnızca beş bölüm bulunur:

| Bölüm | İçerik |
|---|---|
| **Durum** | Dinleyici, yönetici durumu, sistem DNS, Auto-Best sunucu, bağdaştırıcılar, kurulum, otomatik başlangıç, sorgu/önbellek metrikleri ve DNS geri yükleme |
| **Sunucular** | DoH/DoT/UDP sunucuları, RTT, başarı oranı, durum, etkinleştirme, düzenleme, silme ve toplu test |
| **Kurallar** | Öncelik sırasına göre alan adı kuralları; yukarı/aşağı taşıma, etkinleştirme, düzenleme, silme |
| **Canlı Kayıtlar** | Son 1.000 sorgu; metin arama, sonuç filtresi ve kayıt temizleme |
| **Ayarlar** | Windows entegrasyonu, çözümleme, önbellek, performans, ağ, güvenlik/tanılama ve uygulama bilgileri |

- Sayfa başlığı **KalyxDNS**; sol üstte şeffaf logo ve sürüm bulunur.
- Tarayıcı sekmesi ikonu `/favicon.ico` (`assets/logo.ico`) olarak gömülüdür.
- Üst çubukta **Yenile** ve **Önbelleği Temizle** eylemleri her bölümden erişilebilir.
- Bağlantı kesilirse, yedek port etkinse, yönetici izni yoksa veya sistem DNS hatası
  varsa üstte kısa, nötr bir bilgi şeridi görünür. Durum şeridindeki düğmelerle
  yönetici olarak yeniden başlatma veya DNS geri yükleme yapılabilir.
- Ağ ayarları değiştirildiğinde **Ağ** bölümünde "yeniden başlatma gerekir" notu çıkar.
- Ayarlar formu değişiklikleri kirli durumda işaretler; **Sıfırla** kayıtlı değerlere
  döner, **Kaydet** yalnızca form alanlarını uygular. Sistem DNS ve otomatik başlangıç
  anahtarları ayrı API uç noktalarıyla anında uygulanır.
- **Sunucular** bölümü boş başlar; tablo yerine "Henüz DNS sunucusu eklenmedi" yönlendirmesi
  ve **Sunucu Ekle** düğmesi görünür. Sunucu eklenene kadar **Durum** ekranında Auto-Best
  yerine "Sunucu eklenmedi" yazar; **Sistem DNS'ini otomatik yönlendir** anahtarı da
  "önce en az bir etkin upstream sunucu ekleyin" açıklamasıyla devre dışı kalır.

### Ayarlar referansı

| Ayar | Varsayılan | Not |
|---|---|---|
| Sistem DNS'ini otomatik yönlendir | Kapalı | Yönetici + en az bir etkin upstream + etkin dinleyici tam `127.0.0.1:53` gerektirir; anında uygulanır ve otomatik başlangıcı etkinleştirir |
| Windows başlangıcında başlat | Kapalı | Task Scheduler görevi (`--minimized`, arayüz açılmaz); yönetici gerekir; otomatik DNS açıldığında otomatik etkinleşir |
| AAAA kayıtlarını filtrele | Kapalı | AAAA'ya boş `NOERROR`; ANY'den AAAA/RRSIG(AAAA) ayıklar |
| Serve-Stale (RFC 8767) | Açık | Bayat kayıtları arka planda yenilerken döndürür |
| Minimum TTL | 30 sn | 0–86.400 |
| Maksimum TTL | 3600 sn | 1–604.800; minimumdan küçük olamaz |
| Bayat kayıt ömrü | 43.200 sn | 60–604.800 |
| Önbellek boyutu | 5000 | 100–200.000 |
| RTT kontrol sıklığı | 15 sn | 3–3600 |
| Hedge eşiği | 300 ms | 50–5000; zaman aşımından küçük olmalı |
| Sorgu zaman aşımı | 4000 ms | 500–15000; hedge'ten büyük olmalı |
| Birincil DNS adresi | `127.0.0.1:53` | Loopback; yeniden başlatmada etkin |
| Yedek DNS adresi | `127.0.0.1:5353` | Loopback; birincil ile aynı olamaz |
| IPv6 dinleyicisi | Açık | `[::1]:<port>`; yeniden başlatmada etkin |
| Arayüz portu | 19850 | 1024–65535; doluysa sıradaki boş port seçilir |

### Güvenlik ve Tanılama

**Ayarlar → Güvenlik ve Tanılama** bölümü şu pratik bilgileri gösterir:

- Yönetici durumu ve etkin dinleyici.
- Port 53'ün durumu; başka bir süreç veya yetkisiz çalıştırma nedeniyle yedek port
  kullanılıyorsa port sahibi veya neden.
- Sistem DNS durumu ve `kalyxdns.state.json` yolu.
- **53 portu çakışması:** KalyxDNS `127.0.0.1:5353` yedeğine, o da kullanılamıyorsa
  geçici bir loopback portuna geçer; sistem DNS yönlendirmesi kullanılamaz. Çakışan
  hizmet kapatıldıktan sonra yeniden başlatın.
- **DNS geri yükleme:** **DNS Ayarlarını Geri Yükle** düğmesi panelden veya tepsi
  menüsünden tek tıkla çalıştırılır; ani kapanmada durum dosyası sonraki açılışta
  otomatik kurtarılır.
- **SmartScreen/Defender:** Uygulama imzasızdır. Uyarı görürseniz dosyanın kaynağını ve
  SHA-256 özetini doğrulayın; uygulama yalnızca yapılandırılan upstream sunucularına ve
  `127.0.0.1` API'sine bağlanır. Ağ değişiklikleri yalnızca `netsh`, `schtasks` ve
  bağdaştırıcı kayıt defteri okumalarıyla yapılır; gizli ağ çağrısı veya enjeksiyon
  yoktur.

---

## Sistem Tepsisi

Tepsi simgesi gömülü ikonlardan seçilir. `--minimized` ile başlayan gizli örnek
arayüz açmaz; menüden veya Windows aramasında ikinci kez açılarak kullanılabilir.

- **Aktif:** Sistem DNS yönlendirmesi etkin.
- **Pasif:** Sistem DNS yönlendirmesi kapalı.
- **Uyarı:** Son sistem DNS işlemi başarısız ya da yönlendirme istenmesine rağmen etkin
  değil.

Menü:

| Menü öğesi | Davranış |
|---|---|
| **Pencereyi Aç** | Kontrol panelini Edge/Chrome uygulama modunda açar; olmazsa varsayılan tarayıcı |
| **Otomatik DNS: Aktif / Pasif / Kullanılamıyor** | Sistem DNS yönlendirmesini açar/kapatır. Yönetici izni yoksa veya etkin upstream sunucu yoksa devre dışı kalır; ipucunda neden görünür |
| **DNS Ayarlarını Geri Yükle** | Uygulamayı kapatmadan sistem DNS'ini önceki değerlerine döndürür |
| **Önbelleği Temizle** | DNS önbelleğini temizler |
| **Çıkış (DNS Geri Yükle)** | Sistem DNS'ini geri yükler, dinleyicileri durdurur ve çıkar |

Oturum kapanırken (`WM_ENDSESSION`) tepsi kancası son bir acil DNS geri yükleme dener.
Bu, sistem kapanışı sırasında 4 saniyeye kadar sürebilir; normal kapanışta zaten ana
kapanış akışı DNS'i geri yükler.

---

## Sunucular ve Bootstrap

### Varsayılan sunucu yoktur

KalyxDNS hiçbir upstream sunucuyu önceden tanımlamaz. İlk açılışta sunucu listesi boştur;
**Sunucular → Sunucu Ekle** ile DoH, DoT veya UDP sunucusu eklenir. En az bir etkin
sunucu eklenene kadar:

- DNS sorguları `SERVFAIL` ile sonuçlanır.
- **Sistem DNS'ini otomatik yönlendir** etkinleştirilemez; bu, kullanıcıyı internet
  erişimi olmayan bir DNS'e yönlendirmeyi önler.
- **Durum** ekranında Auto-Best yerine "Sunucu eklenmedi" görünür.

Daha önceki bir sürümde oluşturulmuş yapılandırma dosyanız varsa, içinde kayıtlı sunucular
kullanıcı verisi olarak korunur; bunları **Sunucular** bölümünden silebilir veya
düzenleyebilirsiniz.

### Bootstrap ve sağlık testi

- DoH/DoT/UDP istemcilerinde hedef alan adıysa yalnızca bootstrap IP'lere bağlanılır;
  sistem DNS'i kullanılmaz.
- Sertifika doğrulaması ve SNI, yapılandırılan alan adına göre yapılır.
- IP literal hedeflerde bootstrap listesi yok sayılır.
- Sağlık testi `example.com.` A sorgusudur; EWMA `0.3 × yeni + 0.7 × eski` ile güncellenir.
- Ardışık 3 hatada sunucu devre dışı bırakılır; başarılı sonda veya gerçek sorgu
  tarafından geri kazanılır.
- Tüm sunucular çevrimdışıysa havuz son çare olarak sıradaki çevrimdışı sunucuyu dener.
- **Şimdi Test Et** istekleri sıraya alınır; önceki test sürüyorsa atlanmaz.

### Hedge davranışı

- Adaylar sağlıklı + ölçülmüş (en düşük EWMA), sağlıklı + ölçülmemiş, sonra sağlıksız
  sırasıyla denenir.
- İlk yanıt belirlenen `HedgeMs` içinde gelmezse sonraki aday paralel başlatılır.
- `SERVFAIL`, `REFUSED`, `FORMERR`, `NOTIMP` veya taşıma hatasında hemen sonraki adaya
  geçilir.
- İlk geçerli yanıt kazanır; kaybeden denemeler hata sayılmaz.
- Belirli sunucu hedefli kuralda hedge yapılmaz.

---

## Kurallar

- `discord.com` → tam eşleşme.
- `*.discord.com` → `discord.com` ve tüm alt alan adları.
- `ads*.example.com` / `api.*.example.com` → joker desenler.
- `*` → tüm alan adları.
- IDN etiketler punycode'a çevrilir; joker içeren etiketler ASCII olmalıdır.

Hedefler:

- **Auto-Best:** Sağlıklı en düşük EWMA'lı sunucu + hedge.
- **Belirli sunucu:** Yalnızca seçilen sunucu denenir; pasif sunucu hedeflenemez.
- **Block:** `NXDOMAIN` veya boş `NOERROR`; upstream'e gidilmez.

İlk eşleşen etkin kural kazanır. Block kuralı AAAA filtresinden önce değerlendirilir.
Kural ekleme/güncelleme/silme/sıralama işlemleri önbelleği temizler. Bir sunucu kural
tarafından kullanılıyorsa pasifleştirilemez veya silinemez.

---

## Önbellek

- Anahtar: ad + tip + sınıf + EDNS DO + rota + AAAA filtre biti.
- `AXFR`, `IXFR`, `OPT`, `TKEY`, `TSIG` ve ECS/Cookie içeren istekler önbelleğe alınmaz.
- Pozitif TTL, yanıt bölümündeki en küçük TTL'in min/max sınırlarına kırpılmış hâlidir.
- Negatif yanıtlar (NXDOMAIN / NODATA) yalnızca SOA varsa alınır; TTL, SOA TTL'i ile
  SOA MINIMUM'un küçüğüdür.
- `SERVFAIL`, `REFUSED`, `FORMERR`, TC yanıtları ve TTL=0 kayıtlar alınmaz.
- Serve-Stale: bayat kayıtlar 30 saniye TTL ile anında döner ve tek uçuşlu bir arka
  plan yenilemesi başlatılır. Önbellek temizlenirse nesil sayacı eski yenilemelerin
  sonucu geri yazmasını engeller.
- Kapasite dolduğunda LRU kaydı tahliye edilir; dakikada bir süresi geçmiş kayıtlar
  temizlenir.

---

## Windows DNS Yönetimi

1. **Keşif:** Varsayılan IPv4 rotası taşıyan `Up` bağdaştırıcıları rota metriğine göre
   sıralanır. Özgün DNS yapılandırması kayıt defterinden okunur.
2. **Anlık görüntü:** Ad, GUID, özgün DNS listesi ve statik/DHCP durumu kaydedilir.
3. **İki fazlı uygulama:** `kalyxdns.state.json` ilk olarak `active: true` ile yazılır,
   ardından `netsh interface ipv4 set dnsservers` uygulanır.
4. **Hata durumunda geri alma:** Dokunulan bağdaştırıcılar geri alınır; geri alınamayanlar
   durum dosyasında bekletilir.
5. **Geri yükleme:** DHCP ise `source=dhcp`, statikse özgün sunucu listesi yazılır ve
   `ipconfig /flushdns` çağrılır.
6. **Çökme kurtarma:** Her açılışta etkin durum dosyası okunur ve önce geri yüklenir.
   Kurtarma başarısız olursa otomatik DNS tercihi kapatılır ve hata gösterilir.
7. **Kapanış:** API durdurulduktan sonra, dinleyici hâlâ çalışırken DNS geri yüklenir.
   Sistem DNS tercihi (`AutoApplyDNS`) normal kapanışta silinmez; sonraki yönetici
   açılışında yeniden uygulanır. **DNS Ayarlarını Geri Yükle** ise tercihi de kapatır.

Notlar:

- Yalnızca IPv4 DNS ayarları değiştirilir.
- Yönetici olmayan süreçler 1024 altındaki portlara bağlanmaz; yedek port kullanılır.
- Bağdaştırıcı uygulama sırasında kaybolursa atlanır; geri yüklemede artık var olmayan
  bağdaştırıcılar durum dosyasından düşürülür.
- Süreç zorla sonlandırılırsa anında geri yükleme yapılamaz; bir sonraki açılış durum
  dosyasını kullanır. Otomatik başlangıç açıksa bu kurtarma oturum açılışında otomatik
  gerçekleşir.

---

## Güvenlik

- API yalnızca `127.0.0.1` üzerinde dinler; dış ağa port açılmaz.
- Her çalıştırmada 32 baytlık rastgele oturum anahtarı üretilir; `/api/*` uç noktaları
  (sağlık kontrolü hariç) `X-Kalyx-Token` ister. Anahtar günlüğe yazılmaz.
- `Host` başlığı yalnızca `127.0.0.1:<port>`, `localhost:<port>` ve `[::1]:<port>`
  değerlerine izin verir.
- CSP: `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self';
  connect-src 'self'; frame-ancestors 'none'` — satır içi script veya style yoktur.
- JSON gövdeli uç noktalarda bilinmeyen alanlar reddedilir; gövde 1 MiB ile sınırlıdır.
- CORS verilmez. Panel yalnızca aynı kökenden çalışır.
- Dinamik HTML içeriği kaçışlanır; kullanıcı girdisi taslak/şablon olarak yorumlanmaz.
- Günlük yazıcısı, hata pencereleri ve `/api/state` yol alanları bilinen kullanıcı/sistem
  köklerini (`%USERPROFILE%`, `%LOCALAPPDATA%`, `%TEMP%`, `%ProgramFiles%` vb.) ortam
  etiketlerine çevirir; başlangıç, yapılandırma yedeği ve veri dizini tanılama raporlarında
  kullanıcı adı veya ham profil yolu yazılmaz. Veri dizini denemeleri yalnızca maskeli konum
  etiketi, hatanın türü ve seçim durumuyla raporlanır.
- Yapılandırma ve durum dosyaları geçici dosya + atomik değiştirme ile yazılır; bozuk
  yapılandırma yedeklenip varsayılanlara dönülür.
- Kurulum kopyalaması hedef dizinde geçici dosya kullanır. Başlat Menüsü kısayolu gizli
  PowerShell çalıştırmadan doğrudan COM ile oluşturulur.
- Otomatik başlangıç Task Scheduler görevine yazılır; gizli servis, sürücü veya arka plan
  indirme mekanizması eklenmez. Görev `--minimized` ile çalışır; oturum açılışında
  arayüz açılmaz.
- Gizli çalışan örneğin arayüzünü açmak için ikinci başlatma, `%TEMP%` altında yalnızca
  süreç kimliği ve loopback panel adresi içeren bir çalışma zamanı ipucu kullanır. API
  oturum anahtarı bu dosyaya yazılmaz; ikinci süreç anahtarı yalnızca panel HTML'inden
  okur ve `POST /api/system/open-ui` çağrısını loopback dışı adreslere yönlendirmeyi
  reddeden bir istemciyle yapar.
- Kod imzası yoktur. SmartScreen/Defender uyarıları için SHA-256 doğrulaması ve kaynak
  derlemesi önerilir.

---

## Yerel API

Tüm `/api/*` istekleri (yalnızca `/api/health` hariç) `X-Kalyx-Token` başlığı ister.

| Metot ve yol | Açıklama |
|---|---|
| `GET /api/health` | Token gerektirmeyen sağlık kontrolü |
| `GET /api/state` | Tam durum: dinleyici, sunucular, kurallar, ayarlar, kurulum, başlangıç, önbellek, metrikler |
| `GET /api/logs?after=<seq>` | `after` sonrası canlı kayıtlar ve `last_seq` |
| `DELETE /api/logs` | Canlı kayıtları temizler |
| `POST /api/cache/flush` | Önbelleği temizler |
| `POST /api/servers/check` | Tüm etkin sunucuları test eder |
| `POST /api/servers` | Yeni sunucu ekler |
| `PUT /api/servers/{id}` / `DELETE /api/servers/{id}` | Sunucuyu günceller / siler |
| `POST /api/rules` | Yeni kural ekler |
| `PUT /api/rules/{id}` / `DELETE /api/rules/{id}` | Kuralı günceller / siler |
| `POST /api/rules/{id}/move` | `{ "direction": "up" }` veya `"down"` |
| `PUT /api/settings` | Çözümleme, önbellek, performans ve ağ ayarları |
| `POST /api/system/language` | `{ "language": "auto" \\| "tr" \\| "en" }` arayüz dilini kaydeder |
| `POST /api/system/auto-dns` | Sistem DNS yönlendirmesini açar/kapatır |
| `POST /api/system/restore-dns` | DNS'i geri yükler ve tercihi kapatır |
| `POST /api/system/startup` | Task Scheduler logon görevini açar/kapatır |
| `POST /api/system/install` | Program Files'a kurar (yönetici gerekir) |
| `POST /api/system/elevate` | UAC ile aynı veri dizininde yeniden başlatır |
| `POST /api/system/open-ui` | Çalışan örneğin kontrol paneli penceresini açar |

`GET /api/state` içindeki öne çıkan alanlar:

- `runtime.data_dir`, `runtime.data_dir_primary`, `runtime.data_dir_fallback`,
  `runtime.data_dir_temporary`, `runtime.data_dir_reason`, `runtime.data_dir_attempts`:
  etkin/istenen veri dizini (maskeli etiket), yedek modu ve adım adım deneme sonuçları.
- `runtime.language`: `settings.language` tercihine göre etkin arayüz dili (`tr` veya `en`).
- `runtime.fallback_owner` / `runtime.fallback_reason`: yedek portun nedeni ve sahibi.
- `runtime.installed`, `runtime.running_installed`, `runtime.install_dir`,
  `runtime.installed_exe`, `runtime.install_shortcut`: kurulum durumu.
- `startup.configured`, `startup.method`, `startup.target`, `startup.error`,
  `startup.can_manage`: Task Scheduler logon görevi durumu.

Yol alanları (`data_dir`, `config_path`, `log_path`, `state_path`, `exe_path`, kurulum/başlangıç
hedefleri) istemciye ham kullanıcı profili yolu göndermemek için maskeli etiketler içerir.

### Statik içerik

- `GET /` — token enjekte edilmiş panel HTML'i.
- `GET /assets/app.js`, `/assets/i18n.js`, `/assets/styles.css`, `/assets/logo.png`, `/favicon.ico`.
- Yalnızca GET/HEAD desteklenir; bilinmeyen yollar JSON 404 döner.

---

## Klavye, URL ve Kısayollar

- **Sekme URL'leri:** `#status`, `#servers`, `#rules`, `#logs`, `#settings`.
- **Klavye:** Sol menüde `↑/↓` veya `←/→`, `Home`, `End`; modallarda `Esc`, `Tab`/
  `Shift+Tab`; formlarda `Enter` ile kaydetme.
- **Tarayıcı:** `Ctrl+R` / `F5` paneli yeniler.
- **Tepsi:** Pencereyi Aç · Otomatik DNS · DNS Ayarlarını Geri Yükle · Önbelleği Temizle ·
  Çıkış.
- **CLI:** `--minimized`, `--no-tray`, `--listen`, `--fallback-listen`, `--api-port`,
  `--data-dir`, `--no-ipv6`, `--run-seconds`, `--wait-for-lock`, `--version`; veri dizini
  için `KALYXDNS_DATA_DIR` ortam değişkeni.
- Global sistem kısayolu tanımlı değildir.

---

## Logo ve Marka

- `assets/logo-source.png` — sağlanan 1024×1024 kaynak.
- `assets/logo.png` — beyaz zeminden arındırılmış, kırpılmış şeffaf 512×512 marka.
- `assets/logo.ico` — 16, 20, 24, 32, 40, 48, 64, 128, 256 px ikon; uygulama dosyası
  ve favicon tarafından kullanılır.
- `assets/tray-active.ico`, `tray-passive.ico`, `tray-warning.ico` — 16–48 px tepsi
  varyantları.
- `tools/generate_logo.py` — kaynak logodan türetilen tüm varlıkları üretir.
- `tools/logo-preview.png` — açık/koyu yüzeylerde üç durumun önizlemesi.
- `cmd/kalyxdns/rsrc_windows_amd64.syso` — `.exe` dosyasına gömülen ikon + manifest.

Logo; pencere/favicon'unda, sol üst marka alanında, README'de, sistem tepsisinde ve
çalıştırılabilir dosyanın kaynaklarında kullanılır. Gömülü kaynaklardan üretilen bir SVG
yoktur; tüm varlıklar aynı şeffaf raster kaynaktan türetilir.

---

## Testler

```powershell
go test ./...
go vet ./...
```

Test kapsamı:

| Alan | Kapsam |
|---|---|
| `internal/config` | Boş varsayılan sunucu listesi, doğrulama, bootstrap, alan bazlı yükleme, bozuk dosya, sınırlar |
| `internal/router` | Tam/alt alan adı/joker/IDN, öncelik, atomik değişim |
| `internal/cache` | TTL, taze/bayat, negatif önbellek, LRU, nesil koruması |
| `internal/upstream` | Yerel DoH/DoT/UDP sunucuları, HTTP/2, TLS, bootstrap, EWMA, hedge, failover |
| `internal/activation` | İkinci başlatmada çalışan örneğin panelini açma; yalnızca loopback URL/PID içeren çalışma zamanı ipucu |
| `internal/datadir` | Birincil dizin, kalıcı kardeş ve geçici fallback denemeleri; gerçek yazma testi; dosya/salt okunur/erişim engeli sınıflandırması; maskeli ayrıntılı hata |
| `internal/privacy` | Kullanıcı profili, `%LOCALAPPDATA%`, `%TEMP%` ve sistem köklerini raporlarda etiketleme |
| `internal/dnsserver` | UDP/TCP, önbellek, kurallar, AAAA filtresi, serve-stale, yedek port, düşük port/yönetici denetimi |
| `internal/winnet` | Sahte komut çalıştırıcı/bağdaştırıcı ile uygulama, geri alma, kurtarma, port sahibi |
| `internal/api` | Token/Host/CSP, statik varlıklar, CRUD, ayarlar, yeni sistem uç noktaları |
| `internal/app` | Uçtan uca yaşam döngüsü, veri dizini fallback durumu, kurulum (geçici dizin), yükseltme akışı, başlangıç hedefi, otomatik DNS + başlangıç görevi |
| `cmd/kalyxdns` | Normal açılış yönetici uyarısı, UAC yeniden başlatma bayrakları, ikinci başlatma etkinleştirmesi |
| `internal/elevate` | `runas` ile yeniden başlatma; veri dizini, bekleme ve ek bayrakların tırnaklanması |
| `internal/install` | Geçici dizine kopyalama, atomik hedef, ortak/per-user COM Başlat Menüsü kısayolu, per-user kopyanın kurulumda temizlenmesi |
| `internal/autostart` | Görev argümanları (`ONLOGON`, `HIGHEST`), yönetici kontrolü, sahte runner ile oluşturma/silme |
| `cmd/kalyxdns`, `internal/singleinstance` | Veri dizini anahtarı, tek örnek named mutex |

Otomatik testler gerçek ağ ayarlarını değiştirmez:

- `winnet` testleri sahte adaptör kaynağı ve komut çalıştırıcı kullanır.
- `install` testleri yalnızca geçici dizinlere kopyalar ve kısayol yazar; `Program Files`
  dizinine dokunmaz.
- `autostart` testleri Task Scheduler'ı sahte runner ile doğrular.
- `api/app` testleri başlangıç görevini sahte `startupController` ile test eder.

### Gerçek ağ testi

KalyxDNS'in kendi varsayılan sunucusu yoktur. Test dosyasında yalnızca bu isteğe bağlı
ağ testi için tanımlanmış dört genel DoH sunucusuna gerçek sorgu atmak için:

```powershell
$env:KALYXDNS_LIVE_TEST = "1"
go test -v -count=1 ./internal/upstream -run TestLivePublicDoHServers
Remove-Item Env:KALYXDNS_LIVE_TEST
```

Bu test internet gerektirir ve normal `go test ./...` sırasında atlanır; uygulama
yapılandırmasına sunucu eklemez.

### Canlı kabul testi

Yüksek portta başlatıp ham UDP/TCP DNS istemcisiyle RTT seçimi, önbellek, kurallar,
AAAA filtresi ve hedge/failover davranışını API durumuyla karşılaştırın:

```powershell
Start-Process .\KalyxDNS.exe -ArgumentList '--listen','127.0.0.1:15353','--fallback-listen','127.0.0.1:15354','--api-port','19850','--data-dir','.\.live-test','--no-tray','--minimized','--run-seconds','300'
```

Windows'un `nslookup` aracı bazı ortamlarda özel portlu loopback dinleyicisine paket
iletmediği için otomasyonda ham UDP/TCP DNS paketi gönderen bir istemci kullanmak daha
güvenilirdir. `Resolve-DnsName` cmdlet'inin özel port parametresi yoktur.

---

## Sorun Giderme

### Veri dizini açılamıyor / "Erişim engellendi"

KalyxDNS artık `%LOCALAPPDATA%\KalyxDNS` oluşturulamadığında tek bir hata diyaloğuyla
kapanmaz:

1. İstenen dizin gerçek bir yazma/silme testiyle doğrulanır.
2. Başarısız olursa `%LOCALAPPDATA%\KalyxDNS-fallback` denenir.
3. O da başarısızsa `%TEMP%\KalyxDNS-<kısa-kimlik>` altında geçici bir dizin kullanılır.
4. Panelde uyarı, **Ayarlar → Güvenlik ve Tanılama** bölümünde denenen her konum, hata türü ve
   seçilen dizin adım adım gösterilir. Yedek modda sistem DNS yönlendirmesi devre dışıdır.

Tüm adaylar başarısız olursa hata penceresi denenen konumları (maskeli etiketlerle), olası
nedenleri ve uygulanacak adımları listeler. Önemli noktalar:

- **İzin/ACL:** `%LOCALAPPDATA%` üst dizini kullanıcı hesabına yazma izni vermiyorsa veya
  `KalyxDNS` klasörünün sahipliği/ACL'si bozulmuşsa yönetici hesabıyla klasörü yeniden
  adlandırıp uygulamayı tekrar başlatın. KalyxDNS ACL'leri kendiliğinden değiştirmez.
- **Kilitli/salt okunur kalıntı:** Başka bir süreç veya salt okunur bir klasör yazmayı
  engelliyorsa günlükte "dizin başka bir işlem tarafından kullanılıyor" veya "erişim
  engellendi" görünür. Kilitli süreci kapatın veya klasörü yeniden adlandırın.
- **Güvenlik yazılımı:** Windows Defender Denetimli klasör erişimi veya antivirüs engeli
  varsa istisna tanımlayın. Uygulama veri dizinlerinde yalnızca kendi yapılandırma, günlük,
  durum ve UI profil dosyalarını oluşturur.
- **Kısıtlı token / sandbox:** Kısıtlı bir otomasyon veya sandbox ortamında `AppData` yazması
  engellenebilir. Bu durumda izin verilen bir dizini `--data-dir` veya `KALYXDNS_DATA_DIR`
  ile belirtin ya da uygulamayı normal kullanıcı oturumunda/yönetici olarak açın.
- **Geçici yedek:** `%TEMP%` altındaki dizin kalıcı olmayabilir ve yedek modda sistem DNS
  yönlendirmesi kullanılamaz. Kalıcı kullanım için birincil dizinin erişilebilir olmasını
  sağlayın.

### 53 portu kullanılamıyor / yedek port etkin

Günlükte birincil adresin neden kullanılamadığı ve varsa port sahibi yazılır. Nedenler:

- **Yönetici izni yok:** 1024 altındaki portlar yönetici süreçte bağlanır. Arayüzdeki
  **Yönetici Olarak Yeniden Başlat** düğmesini kullanın.
- **Başka süreç:** Başka bir DNS sunucusu, ICS/Hyper-V hizmeti veya eski bir KalyxDNS
  süreci 53 portunu tutuyor olabilir. Port sahibini durdurup yeniden başlatın.
- Yedek port etkin modda sistem DNS yönlendirmesi kullanılamaz. Yapılandırılan yedek
  adres de kullanılamıyorsa (ör. Windows mDNS 5353'ü kullanıyorsa) KalyxDNS geçici bir
  loopback portuna geçer; etkin adres panelde ve günlükte yazar.

Yapılandırılan yedek adresle birlikte geçici port da bağlanamazsa uygulama başlangıç
hatası verir.

### "Sistem DNS yönlendirmesi yönetici izni gerektirir"

Uygulamayı yönetici olarak yeniden başlatın. Yönetici olmadan DNS proxy'si (yüksek portta
veya yedek portta), önbellek, kurallar ve panel çalışmaya devam eder; yalnızca sistem DNS
yönlendirmesi ve düşük port kullanımı kısıtlanır.

### Sistem DNS değişmiyor

- Etkin dinleyicinin tam olarak `127.0.0.1:53` olduğundan ve yedek porta düşülmediğinden
  emin olun.
- Yönetici yetkisini ve bağdaştırıcı durumunu kontrol edin.
- **DNS Ayarlarını Geri Yükle** düğmesini kullanın veya yönetici olarak yeniden başlatın.
- Bekleyen kayıtlar `kalyxdns.state.json` içinden otomatik kurtarılır.

### Program Files'a kurulum başarısız

- **Durum → Program Files'a Kur** düğmesi yalnızca yönetici süreçte etkindir.
- Kurulu kopya çalışıyorsa üzerine yazılamaz; önce onu kapatın.
- Başlat Menüsü kısayolu oluşturulamazsa hata panelde gösterilir; kopyalanan exe yine de
  hedef dizinde kalır.

### Otomatik başlangıç açılamıyor

Task Scheduler görevi oluşturmak yönetici yetkisi ister. Arayüzdeki yönetici uyarısını
kullanın. Görev yönetici hesabı altında oluşturulduğu için, farklı bir kullanıcı hesabıyla
yüksek yetki alındıysa görev o hesap için tanımlanır.

### Panel açılmıyor

Güncel adres, etkin veri dizinindeki `kalyxdns.log` içindeki "Kontrol paneli hazır"
satırında ve `/api/state` yanıtındaki `runtime.ui_url` alanında yazılıdır. Etkin veri dizini
panelde **Uygulama** bölümünde veya `runtime.data_dir` alanında (maskeli etiketle) görünür;
veri dizini yedeğe düşmüşse günlük normal konumda değil yedek dizinde olabilir. Port
doluysa sıradaki uygun port seçilir. Panel yalnızca bu makineden erişilebilir.

### Sistem tepsisi simgesi görünmüyor

Explorer kabuğu oturum açılışında henüz hazır değilse tepsi başlatılamayabilir.
Günlükte `Sistem tepsisi 5 saniye içinde başlatılamadı` satırı görünür; DNS ve panel
arka planda çalışmaya devam eder. Kapanış istendiğinde uygulama takılı kalmaz. Explorer
hazır olduktan sonra uygulamayı yeniden başlatın.

### SmartScreen / Defender uyarısı

`KalyxDNS.exe` imzalanmamıştır. Uyarı çıkarsa dosyayı yalnızca güvendiğiniz kaynaktan
(indirdiğiniz depo sürümü veya kendi derlemeniz) çalıştırın; SHA-256 özetini karşılaştırın.
Defender geçmişinde uygulamanın yalnızca `netsh`, `schtasks` ve COM kısayol işlemlerini
yapması beklenir. Kaynak kod açıktır ve ağ çağrıları yapılandırılan upstream sunucuları
ile `127.0.0.1` API'siyle sınırlıdır.

---

## Bilinen Sınırlamalar

- Yalnızca Windows 10/11 x64 hedeflenir.
- Sistem DNS entegrasyonu IPv4 ile sınırlıdır.
- DNS-over-QUIC / HTTP/3 ve yerel DNSSEC doğrulama motoru yoktur.
- Kurallar yalnızca alan adı desenine göredir; istemci IP'si, saat veya kayıt tipi
  koşulları desteklenmez.
- Sağlık sondası sabit olarak `example.com.` A sorgusudur.
- Süreç zorla sonlandırılırsa DNS anında geri yüklenemez; bir sonraki açılışta
  `kalyxdns.state.json` üzerinden kurtarılır.
- `--no-tray` modunda oturum kapanışı kancası yoktur; kurtarma sonraki açılışa kalır.
- Yönetici yetkisi, UAC iznine ve Task Scheduler politikalarına bağlıdır; kısıtlı
  kurumsal ortamlarda görev oluşturma engellenebilir.
- Program Files kurulumu yönetici tarafından onaylanmalıdır; sihirli, sessiz veya
  imzalı bir MSI/EXE yükleyici yoktur.
- Uygulama manifesti `asInvoker` kullanır; yükseltme gerektiren işlemler çalışma
  zamanında denetlenir ve UAC ile yeniden başlatma sunulur.
- Veri dizini yedeğe düşerse kullanılan geçici dizin kalıcı olmayabilir ve sistem DNS
  yönlendirmesi devre dışı kalır. KalyxDNS bozuk ACL'leri otomatik onarmaz; birincil
  dizinin izinleri kullanıcı veya yönetici tarafından düzeltilmelidir.
- Genel sistem kısayolu ve otomatik güncelleme yoktur.
- `KalyxDNS.exe` imzasızdır.

---

## English Overview

KalyxDNS is a local DNS proxy and control panel for Windows 10/11 written in Go. It
listens on loopback, evaluates priority-ordered domain rules, caches answers with
RFC 8767 serve-stale, and forwards queries through an EWMA-scored pool of DoH, DoT and
UDP resolvers with hedged failover. No upstream resolver is preconfigured: the server
list starts empty and the user adds DoH, DoT or UDP servers manually. Upstream hostnames
are dialed only through explicit bootstrap IPs to avoid resolution loops. Active Windows
adapters can be pointed at `127.0.0.1`; the original DNS/DHCP configuration is stored
atomically in `kalyxdns.state.json` and restored on normal exit, tray quit, session end or
the next launch after a crash.

The embedded panel uses a restrained matte dark theme with five sections: Status,
Servers, Rules, Live Logs and Settings. It shows elevation requirements, port fallback
reasons and the port owner, installation state, and the Task Scheduler logon task. The
data directory falls back to a sibling directory and finally to an isolated `%TEMP%`
directory when `%LOCALAPPDATA%\KalyxDNS` cannot be created or written; the panel explains
each attempted location with masked labels, keeps system DNS takeover disabled while a
fallback is active, and never writes raw profile paths into logs or diagnostics. An
elevated UI can install the executable to `C:\Program Files\KalyxDNS`, create a Start
Menu shortcut, and register a `KalyxDNS` logon task with highest privileges. A
normal non-elevated launch shows a Yes/No warning to restart through UAC or continue in
limited mode; an elevated launch starts without that warning. Turning on automatic DNS
takeover also schedules a hidden `--minimized` logon task, so after a reboot the app
re-applies DNS without opening a window. When the app is already hidden in the tray, a
second launch from Windows Search/Start or the tray menu opens the running instance's
panel. The manifest stays `asInvoker`; privilege checks are enforced at runtime for ports
below 1024, system DNS takeover, installation and scheduled-task management.

The brand assets are derived from the supplied transparent logo source and embedded
into the executable, panel, favicon and system-tray variants. The UI, API and tray run
without Node/WebView build tooling: the browser window is Chromium app mode when
available, with the default browser as fallback. The local API binds only to
`127.0.0.1`, requires a per-run random token, validates the Host header, applies a strict
CSP and never logs the token. The binary is not code-signed; verify the SHA-256 digest
or build from source if SmartScreen warns.

Build (Go 1.26+ on Windows x64):

```powershell
go test ./...
go build -trimpath -ldflags "-s -w -H=windowsgui" -o KalyxDNS.exe ./cmd/kalyxdns
```

Licensed under the MIT License.

---

## Lisans

[MIT](LICENSE) © 2026 AxonFlix · [kalyxdns.com](https://kalyxdns.com) · [github.com/AxonFlix/KalyxDNS](https://github.com/AxonFlix/KalyxDNS)
