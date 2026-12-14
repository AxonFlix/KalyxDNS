package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// OpenUIWindow opens the embedded control panel. On Windows it prefers an
// Edge/Chrome "app mode" window (no address bar), backed by an isolated profile
// under the data directory, and falls back to the default browser.
func (s *Service) OpenUIWindow() error {
	s.mu.Lock()
	url := s.uiURL
	dataDir := s.dataDir
	s.mu.Unlock()
	if url == "" {
		return fmt.Errorf("kontrol paneli adresi henüz hazır değil")
	}
	s.logger.Printf("Kontrol paneli penceresi açılıyor: %s", url)
	if err := openAppWindow(url, dataDir); err != nil {
		s.logger.Printf("Kontrol paneli açılamadı: %v", err)
		return err
	}
	return nil
}

func openAppWindow(url, dataDir string) error {
	if browser := findChromiumBrowser(); browser != "" {
		profile := filepath.Join(dataDir, "ui-profile")
		_ = os.MkdirAll(profile, 0o755)
		args := []string{
			"--app=" + url,
			"--window-size=1440,920",
			"--user-data-dir=" + profile,
			"--no-first-run",
			"--no-default-browser-check",
		}
		if err := startDetached(browser, args...); err == nil {
			return nil
		}
	}
	return openWithDefaultHandler(url)
}

func findChromiumBrowser() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	var roots []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if value := os.Getenv(env); value != "" {
			roots = append(roots, value)
		}
	}
	for _, root := range roots {
		candidates := []string{
			filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
		}
		for _, candidate := range candidates {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

func openWithDefaultHandler(url string) error {
	switch runtime.GOOS {
	case "windows":
		return startDetached("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		return startDetached("open", url)
	default:
		return startDetached("xdg-open", url)
	}
}

func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
