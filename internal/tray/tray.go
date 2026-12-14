// Package tray integrates KalyxDNS with the Windows system tray using the
// embedded logo and a small Turkish context menu.
package tray

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/AxonFlix/KalyxDNS/assets"
	"github.com/getlantern/systray"
)

// Status is the live state used to keep the tray menu in sync.
type Status struct {
	AutoDesired    bool
	AutoActive     bool
	AutoCompatible bool
	AutoReason     string
	AutoError      string
	DNSAddr        string
}

// Callbacks connects tray menu items to application behaviour.
type Callbacks struct {
	OpenWindow   func() error
	ToggleDNS    func()
	RestoreDNS   func()
	FlushCache   func()
	Quit         func()
	OnSessionEnd func()
	Status       func() Status
	Logger       *log.Logger
}

// Run blocks on the system tray message loop. It must be called from the main
// goroutine on Windows. Cancelling ctx (for example from an OS signal) closes
// the tray; the caller performs DNS rollback after Run returns.
func Run(ctx context.Context, cb Callbacks) {
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	ready := make(chan struct{})

	// The cancellation watcher must be armed before systray.Run: if tray
	// initialisation fails after creating the hidden message window, the
	// library never calls onReady, but systray.Quit can still close that window
	// and unblock its message loop. A short grace period avoids quitting
	// before the library has created its window when ctx is already cancelled.
	go func() {
		select {
		case <-ctx.Done():
			select {
			case <-ready:
			case <-time.After(2 * time.Second):
			}
			systray.Quit()
		case <-done:
		}
	}()

	// A failed systray initialisation leaves Run blocked in the library's
	// message loop without invoking onReady. Record that fact and leave the
	// last-resort exit to the watchdog in main.
	go func() {
		select {
		case <-ready:
		case <-done:
		case <-time.After(5 * time.Second):
			if cb.Logger != nil {
				cb.Logger.Printf("Sistem tepsisi 5 saniye içinde başlatılamadı; DNS ve kontrol paneli arka planda çalışmaya devam ediyor")
			}
		}
	}()

	systray.Run(func() {
		close(ready)
		onReady(ctx, cb, done)
	}, func() {
		if cb.OnSessionEnd != nil {
			cb.OnSessionEnd()
		}
		close(done)
	})
}

func onReady(ctx context.Context, cb Callbacks, done <-chan struct{}) {
	systray.SetIcon(assets.TrayPassiveICO)
	systray.SetTitle("KalyxDNS")
	systray.SetTooltip("KalyxDNS")
	if cb.Logger != nil {
		cb.Logger.Printf("Sistem tepsisi hazır")
	}

	openItem := systray.AddMenuItem("Pencereyi Aç", "KalyxDNS kontrol panelini aç")
	systray.AddSeparator()
	dnsItem := systray.AddMenuItemCheckbox("Otomatik DNS: Pasif", "Sistem DNS'ini 127.0.0.1 adresine yönlendir veya geri yükle", false)
	restoreItem := systray.AddMenuItem("DNS Ayarlarını Geri Yükle", "Sistem DNS ayarlarını önceki değerlerine döndür")
	flushItem := systray.AddMenuItem("Önbelleği Temizle", "DNS önbelleğindeki tüm kayıtları temizle")
	systray.AddSeparator()
	quitItem := systray.AddMenuItem("Çıkış (DNS Geri Yükle)", "KalyxDNS'den çık ve sistem DNS ayarlarını geri yükle")

	lastIcon := "passive"
	refresh := func() {
		if cb.Status == nil {
			return
		}
		status := cb.Status()
		canToggle := status.AutoCompatible || status.AutoDesired || status.AutoActive
		if status.AutoDesired || status.AutoActive {
			dnsItem.SetTitle("Otomatik DNS: Aktif")
			dnsItem.Check()
		} else if !status.AutoCompatible {
			dnsItem.SetTitle("Otomatik DNS: Kullanılamıyor")
			dnsItem.Uncheck()
		} else {
			dnsItem.SetTitle("Otomatik DNS: Pasif")
			dnsItem.Uncheck()
		}
		if canToggle {
			dnsItem.Enable()
			dnsItem.SetTooltip("Sistem DNS'ini 127.0.0.1 adresine yönlendir veya geri yükle")
		} else {
			dnsItem.Disable()
			tip := status.AutoReason
			if tip == "" {
				tip = "Otomatik DNS için yönetici izni ve etkin bir sunucu gerekir"
			}
			dnsItem.SetTooltip(tip)
		}
		iconName := "passive"
		iconBytes := assets.TrayPassiveICO
		switch {
		case status.AutoError != "" || (status.AutoDesired && !status.AutoActive):
			iconName = "warning"
			iconBytes = assets.TrayWarningICO
		case status.AutoDesired || status.AutoActive:
			iconName = "active"
			iconBytes = assets.TrayActiveICO
		}
		if iconName != lastIcon {
			systray.SetIcon(iconBytes)
			lastIcon = iconName
		}
		switch {
		case status.AutoError != "":
			systray.SetTooltip("KalyxDNS — Sistem DNS hatası: " + shorten(status.AutoError, 96))
		case status.AutoActive:
			systray.SetTooltip("KalyxDNS — Sistem DNS 127.0.0.1 üzerinden yönlendiriliyor")
		default:
			addr := status.DNSAddr
			if addr == "" {
				addr = "127.0.0.1"
			}
			systray.SetTooltip(fmt.Sprintf("KalyxDNS — Yerel DNS: %s", addr))
		}
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-openItem.ClickedCh:
				if cb.OpenWindow != nil {
					go func() { _ = cb.OpenWindow() }()
				}
			}
		}
	}()

	go func() {
		// Immediate sync, then poll while the menu is alive.
		refresh()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				refresh()
			case <-dnsItem.ClickedCh:
				if cb.ToggleDNS != nil {
					go func() {
						cb.ToggleDNS()
						refresh()
					}()
				}
			case <-restoreItem.ClickedCh:
				if cb.RestoreDNS != nil {
					go func() {
						cb.RestoreDNS()
						refresh()
					}()
				}
			case <-flushItem.ClickedCh:
				if cb.FlushCache != nil {
					go cb.FlushCache()
				}
			case <-quitItem.ClickedCh:
				if cb.Quit != nil {
					cb.Quit()
				} else {
					systray.Quit()
				}
				return
			}
		}
	}()
}

func shorten(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max-1]) + "…"
}
