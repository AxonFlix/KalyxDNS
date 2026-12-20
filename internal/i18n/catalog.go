package i18n

var turkishMessages = map[string]string{
	// Main process, native dialogs and startup messages.
	"main.title.startup":         "KalyxDNS başlatılamadı",
	"main.title.controlPanel":    "Kontrol paneli başlatılamadı",
	"main.title.shutdown":        "KalyxDNS kapanırken hata",
	"main.title.alreadyRunning":  "KalyxDNS zaten çalışıyor",
	"main.title.relaunchFailed":  "KalyxDNS - Yönetici olarak yeniden başlatılamadı",
	"main.title.uacRequired":     "KalyxDNS - Yönetici izni gerekli",
	"main.error.unexpectedArg":   "KalyxDNS: beklenmeyen argüman: %s",
	"main.error.apiPortRange":    "KalyxDNS: --api-port 1024-65535 aralığında olmalıdır",
	"main.error.resolveDataDir":  "veri dizini çözümlenemedi",
	"main.error.shutdownDNS":     "kapanış sırasında sistem DNS geri yükleme hatası",
	"main.error.executablePath":  "Uygulama yolu belirlenemedi. Sınırlı modda devam ediliyor.",
	"main.error.continueLimited": "Sınırlı modda devam ediliyor.",
	"main.alreadyRunning":        "KalyxDNS bu veri dizini için zaten çalışıyor. Kontrol panelini açmak için sistem tepsisindeki KalyxDNS simgesine tıklayın.",
	"main.headless.running":      "KalyxDNS %s çalışıyor. Kontrol paneli: %s\nÇıkmak için Ctrl+C.",
	"main.uac.message": "KalyxDNS sistem DNS ayarlarını değiştirmek ve 53 portunu kullanmak için yönetici izni gerektirir.\n\n" +
		"Yönetici olarak yeniden başlatılsın mı?\n\n" +
		"Evet: UAC onayından sonra yönetici olarak açılır.\n" +
		"Hayır: Sınırlı modda devam eder; sistem DNS yönlendirmesi kullanılamaz.",

	// Tray menu.
	"tray.open":                "Pencereyi Aç",
	"tray.open.tooltip":        "KalyxDNS kontrol panelini aç",
	"tray.dns.active":          "Otomatik DNS: Aktif",
	"tray.dns.unavailable":     "Otomatik DNS: Kullanılamıyor",
	"tray.dns.inactive":        "Otomatik DNS: Pasif",
	"tray.dns.tooltip":         "Sistem DNS'ini 127.0.0.1 adresine yönlendir veya geri yükle",
	"tray.dns.disabledTooltip": "Otomatik DNS için yönetici izni ve etkin bir sunucu gerekir",
	"tray.restore":             "DNS Ayarlarını Geri Yükle",
	"tray.restore.tooltip":     "Sistem DNS ayarlarını önceki değerlerine döndür",
	"tray.flush":               "Önbelleği Temizle",
	"tray.flush.tooltip":       "DNS önbelleğindeki tüm kayıtları temizle",
	"tray.quit":                "Çıkış (DNS Geri Yükle)",
	"tray.quit.tooltip":        "KalyxDNS'den çık ve sistem DNS ayarlarını geri yükle",
	"tray.tooltip.error":       "KalyxDNS — Sistem DNS hatası: %s",
	"tray.tooltip.active":      "KalyxDNS — Sistem DNS 127.0.0.1 üzerinden yönlendiriliyor",
	"tray.tooltip.local":       "KalyxDNS — Yerel DNS: %s",

	// Automatic DNS compatibility explanations.
	"auto.reason.dataDirFallback":  "Yedek veri dizini etkin olduğu için sistem DNS yönlendirmesi kullanılamaz. Normal veri dizini erişilebilir olduğunda yeniden başlatın",
	"auto.reason.adminRequired":    "Sistem DNS'ini değiştirmek için KalyxDNS'i yönetici olarak çalıştırın",
	"auto.reason.noServer":         "Sistem DNS yönlendirmesi için önce en az bir etkin upstream sunucu ekleyin",
	"auto.reason.listenerNotReady": "DNS dinleyicisi henüz hazır değil",
	"auto.reason.wrongAddress":     "Sistem DNS yönlendirmesi yalnızca 127.0.0.1:53 üzerinde kullanılabilir; etkin adres: %s",
}

var englishMessages = map[string]string{
	// Main process, native dialogs and startup messages.
	"main.title.startup":         "KalyxDNS could not start",
	"main.title.controlPanel":    "The control panel could not start",
	"main.title.shutdown":        "KalyxDNS shutdown error",
	"main.title.alreadyRunning":  "KalyxDNS is already running",
	"main.title.relaunchFailed":  "KalyxDNS - Could not restart as administrator",
	"main.title.uacRequired":     "KalyxDNS - Administrator rights required",
	"main.error.unexpectedArg":   "KalyxDNS: unexpected argument: %s",
	"main.error.apiPortRange":    "KalyxDNS: --api-port must be between 1024 and 65535",
	"main.error.resolveDataDir":  "could not resolve the data directory",
	"main.error.shutdownDNS":     "system DNS restore failed during shutdown",
	"main.error.executablePath":  "The application path could not be determined. Continuing in limited mode.",
	"main.error.continueLimited": "Continuing in limited mode.",
	"main.alreadyRunning":        "KalyxDNS is already running for this data directory. Click the KalyxDNS icon in the system tray to open the control panel.",
	"main.headless.running":      "KalyxDNS %s is running. Control panel: %s\nPress Ctrl+C to quit.",
	"main.uac.message": "KalyxDNS requires administrator rights to change system DNS settings and use port 53.\n\n" +
		"Restart as administrator?\n\n" +
		"Yes: Restarts as administrator after UAC approval.\n" +
		"No: Continues in limited mode; system DNS redirection is unavailable.",

	// Tray menu.
	"tray.open":                "Open Window",
	"tray.open.tooltip":        "Open the KalyxDNS control panel",
	"tray.dns.active":          "Automatic DNS: Active",
	"tray.dns.unavailable":     "Automatic DNS: Unavailable",
	"tray.dns.inactive":        "Automatic DNS: Off",
	"tray.dns.tooltip":         "Redirect system DNS to 127.0.0.1 or restore it",
	"tray.dns.disabledTooltip": "Automatic DNS requires administrator rights and an enabled server",
	"tray.restore":             "Restore DNS Settings",
	"tray.restore.tooltip":     "Restore system DNS to its previous values",
	"tray.flush":               "Flush Cache",
	"tray.flush.tooltip":       "Remove all entries from the DNS cache",
	"tray.quit":                "Quit (Restore DNS)",
	"tray.quit.tooltip":        "Quit KalyxDNS and restore system DNS",
	"tray.tooltip.error":       "KalyxDNS — System DNS error: %s",
	"tray.tooltip.active":      "KalyxDNS — System DNS is redirected through 127.0.0.1",
	"tray.tooltip.local":       "KalyxDNS — Local DNS: %s",

	// Automatic DNS compatibility explanations.
	"auto.reason.dataDirFallback":  "Automatic DNS redirection is unavailable while a fallback data directory is active. Restart when the normal data directory is accessible",
	"auto.reason.adminRequired":    "Run KalyxDNS as administrator to change system DNS settings",
	"auto.reason.noServer":         "Add at least one enabled upstream server before enabling automatic DNS redirection",
	"auto.reason.listenerNotReady": "The DNS listener is not ready yet",
	"auto.reason.wrongAddress":     "Automatic DNS redirection is only available on 127.0.0.1:53; active address: %s",
}
