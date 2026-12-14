// Package assets embeds the KalyxDNS brand assets into the binary so the GUI,
// web control panel and system tray never depend on external files.
package assets

import _ "embed"

// LogoPNG is the transparent 512x512 mark used by the control panel and README.
//
//go:embed logo.png
var LogoPNG []byte

// LogoICO is the multi-resolution Windows icon used by the executable and
// as the browser favicon.
//
//go:embed logo.ico
var LogoICO []byte

// TrayActiveICO is the full-colour tray icon used while auto-DNS is active.
//
//go:embed tray-active.ico
var TrayActiveICO []byte

// TrayPassiveICO is the neutral monochrome tray icon used while auto-DNS is off.
//
//go:embed tray-passive.ico
var TrayPassiveICO []byte

// TrayWarningICO is the full-colour tray icon with an amber warning marker.
//
//go:embed tray-warning.ico
var TrayWarningICO []byte
