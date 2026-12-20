# KalyxDNS v1.1.0

**Türkçe özet:** KalyxDNS v1.1.0, DNS proxy ve otomatik Windows DNS devralımındaki kararlılık hatalarını düzeltir; ağ değişikliklerine göre uzlaştırma ekler ve kontrol paneli, tepsi, yerel pencereler, site ve README'yi Türkçe/İngilizce olarak sunar. [Kurulum paketini indir](https://github.com/AxonFlix/KalyxDNS/releases/download/v1.1.0/KalyxDNS-Setup-1.1.0.exe) · `KalyxDNS-Setup-1.1.0.exe` · SHA-256: `2d28a524fba62f0aded242bcc0d7ba5e74da1e84ab2b10a836f3a4c5247cd573`

**English summary:** KalyxDNS v1.1.0 fixes stability bugs in the DNS proxy and automatic Windows DNS takeover, adds network-change reconciliation, and delivers Turkish/English support across the control panel, tray, native dialogs, website and README. [Download the installer](https://github.com/AxonFlix/KalyxDNS/releases/download/v1.1.0/KalyxDNS-Setup-1.1.0.exe) · `KalyxDNS-Setup-1.1.0.exe` · SHA-256: `2d28a524fba62f0aded242bcc0d7ba5e74da1e84ab2b10a836f3a4c5247cd573`

### Neler Yeni (TR)

#### Eklenen

- Türkçe/İngilizce kontrol paneli: tüm arayüz metinleri için `tr`/`en` sözlüğü, `TR | EN` dil değiştirici ve dil tercihinin `localStorage` ile `settings.language` alanında kalıcı tutulması.
- Tepsi menüsü, UAC uyarısı ve yerel hata pencereleri için seçilen dili veya Windows görüntüleme dilini izleyen yerelleştirme.
- İki dilli tanıtım sitesi (`/` ve `/en/`): dil değiştirici, canonical, `hreflang` (`tr`, `en`, `x-default`), Open Graph/Twitter ve JSON-LD desteği.
- Ağ değişikliklerinde yeni etkin bağdaştırıcıları ve sıfırlanan DNS ayarlarını otomatik DNS devralımına ekleyen periyodik uzlaştırma.

#### Düzeltilen

- DoH istemcisinde yarım kalan HTTP/2 bağlantıları için zaman aşımları, hedef başına ayrı aktarım ve hata sonrası boşta bağlantıların atılması.
- Bootstrap hedefi başına sorgu bütçesi; ilk hedefin tüm zaman aşımını tüketmesi engellendi.
- İptal edilen sağlık testleri ve sorguların sunucu sağlığını bozması; probe zaman aşımı okumasındaki veri yarışı giderildi.
- Önbellek anahtarında EDNS varlığı, RD/CD bitleri ve soru büyük/küçük harf farkı; CNAME'li NODATA ve ek/otorite TTL'lerinin ömür hesabı; sınırlı sayıda stale yenileme.
- Otomatik DNS'te kendi `127.0.0.1` değerini özgün ayar sanma, güvenilmez bağdaştırıcı anlık görüntülerini reddetme, son etkin sunucuyu kapatma/silmeye izin vermeme ve başarısız geri almada temiz bağlam kullanma.
- Başlatma hatasından sonra kapanışta sistem DNS geri yüklemenin atlanması; art arda biriken sağlık testi goroutine'leri; port çakışması hata mesajında port sahibinin gösterilmemesi.

#### İyileştirilen

- Ağ erişilemezken veya uyku/uyanma sonrasında DoH/DoT bağlantılarının yenilenmesi ve sağlık kontrollerinin toplu yürütülmesi.
- Daha açık hata mesajları, son etkin upstream koruması ve otomatik DNS tercihinin ağ hazır olduğunda yeniden denenmesi.
- Varsayılan upstream listesi boş kalır; güvenlik ile yedekleme/geri yükleme garantileri korunur.
- Regresyon testleri: iptal edilen sağlık kontrolleri, bootstrap bütçesi, önbellek TTL/EDNS davranışı, adaptör eşleştirme, rollback bağlamı, dil ayarı ve UI sözlük anahtar eşitliği.
- İki dilli site meta verisini her iki sayfada güncelleyen sürüm otomasyonu.

### What's New (EN)

#### Added

- Turkish/English control panel with complete `tr`/`en` dictionaries, a `TR | EN` switcher and persistence of the language preference in `localStorage` and `settings.language`.
- Tray menu, UAC warning and native error-dialog localization based on the selected language or the Windows display language.
- Bilingual site (`/` and `/en/`) with language switcher, canonical, `hreflang` (`tr`, `en`, `x-default`), Open Graph/Twitter and JSON-LD support.
- Periodic automatic DNS takeover reconciliation that adds newly active adapters and repairs reset DNS settings after network changes.

#### Fixed

- DoH HTTP/2 timeouts, per-target transports and idle-connection eviction after failures to recover from half-open connections.
- Per-bootstrap-target query budgets so a blackholed first target cannot consume the whole timeout.
- Canceled health checks and queries no longer poison server health; fixed a probe-timeout data race.
- Cache keys now include EDNS presence, RD/CD bits and question case; CNAME-only NODATA and authority/additional TTLs bound entry lifetime; stale refresh work is bounded.
- Automatic DNS no longer mistakes its own `127.0.0.1` value for an original setting, rejects unreliable adapter snapshots, protects the last enabled upstream and rolls back with a fresh context.
- Shutdown restores DNS even when initialization failed; coalesced health-check goroutines; port-conflict errors now include the port owner.

#### Improved

- Upstream connections are refreshed after network loss or sleep/resume, and health probes are coalesced.
- Clearer error reporting, last-upstream protection and retry of automatic DNS takeover when the network becomes ready.
- The default upstream list remains empty; security and backup/restore guarantees are preserved.
- Regression coverage for canceled probes, bootstrap budgets, cache TTL/EDNS behavior, adapter matching, rollback context, language settings and UI dictionary key parity.
- Release automation updates metadata on both localized site pages.
