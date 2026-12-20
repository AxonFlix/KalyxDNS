// Package tray integrates KalyxDNS with the Windows system tray using the
// embedded logo and a context menu localized from the active language.
package tray

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/AxonFlix/KalyxDNS/assets"
	"github.com/AxonFlix/KalyxDNS/internal/i18n"
	"github.com/getlantern/systray"
)

// Status is the live state used to keep the tray menu in sync.
type Status struct {
	Language       string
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
	language := i18n.Resolve(i18n.Auto)
	text := func(key string, args ...any) string { return i18n.Text(language, key, args...) }

	systray.SetIcon(assets.TrayPassiveICO)
	systray.SetTitle("KalyxDNS")
	systray.SetTooltip("KalyxDNS")
	if cb.Logger != nil {
		cb.Logger.Printf("Sistem tepsisi hazır")
	}

	openItem := systray.AddMenuItem(text("tray.open"), text("tray.open.tooltip"))
	systray.AddSeparator()
	dnsItem := systray.AddMenuItemCheckbox(text("tray.dns.inactive"), text("tray.dns.tooltip"), false)
	restoreItem := systray.AddMenuItem(text("tray.restore"), text("tray.restore.tooltip"))
	flushItem := systray.AddMenuItem(text("tray.flush"), text("tray.flush.tooltip"))
	systray.AddSeparator()
	quitItem := systray.AddMenuItem(text("tray.quit"), text("tray.quit.tooltip"))

	lastIcon := "passive"
	var refreshMu sync.Mutex
	refresh := func() {
		refreshMu.Lock()
		defer refreshMu.Unlock()
		if cb.Status == nil {
			return
		}
		status := cb.Status()
		language = i18n.Resolve(status.Language)
		text = func(key string, args ...any) string { return i18n.Text(language, key, args...) }
		openItem.SetTitle(text("tray.open"))
		openItem.SetTooltip(text("tray.open.tooltip"))
		restoreItem.SetTitle(text("tray.restore"))
		restoreItem.SetTooltip(text("tray.restore.tooltip"))
		flushItem.SetTitle(text("tray.flush"))
		flushItem.SetTooltip(text("tray.flush.tooltip"))
		quitItem.SetTitle(text("tray.quit"))
		quitItem.SetTooltip(text("tray.quit.tooltip"))
		canToggle := status.AutoCompatible || status.AutoDesired || status.AutoActive
		if status.AutoDesired || status.AutoActive {
			dnsItem.SetTitle(text("tray.dns.active"))
			dnsItem.Check()
		} else if !status.AutoCompatible {
			dnsItem.SetTitle(text("tray.dns.unavailable"))
			dnsItem.Uncheck()
		} else {
			dnsItem.SetTitle(text("tray.dns.inactive"))
			dnsItem.Uncheck()
		}
		if canToggle {
			dnsItem.Enable()
			dnsItem.SetTooltip(text("tray.dns.tooltip"))
		} else {
			dnsItem.Disable()
			tip := status.AutoReason
			if tip == "" {
				tip = text("tray.dns.disabledTooltip")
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
			systray.SetTooltip(text("tray.tooltip.error", shorten(status.AutoError, 96)))
		case status.AutoActive:
			systray.SetTooltip(text("tray.tooltip.active"))
		default:
			addr := status.DNSAddr
			if addr == "" {
				addr = "127.0.0.1"
			}
			systray.SetTooltip(text("tray.tooltip.local", addr))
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
