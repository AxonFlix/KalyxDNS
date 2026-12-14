// Package install implements the self-installation flow that copies KalyxDNS
// into Program Files and creates its Start Menu shortcut. The data directory
// always remains under %LOCALAPPDATA%\KalyxDNS.
package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// AppName is the installation folder and product name.
	AppName = "KalyxDNS"
	// ExeName is the installed executable name.
	ExeName = "KalyxDNS.exe"
)

// Paths describes the fixed installation locations.
type Paths struct {
	InstallDir       string
	ExePath          string
	ShortcutPath     string
	UserShortcutPath string
}

// DefaultPaths returns the machine-wide installation paths under Program Files
// and the common Start Menu. Data remains in per-user %LOCALAPPDATA%.
func DefaultPaths() Paths {
	programFiles := strings.TrimSpace(os.Getenv("ProgramFiles"))
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	dir := filepath.Join(programFiles, AppName)
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		programData = `C:\ProgramData`
	}
	userShortcut := ""
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		if configDir, err := os.UserConfigDir(); err == nil {
			appData = strings.TrimSpace(configDir)
		}
	}
	if appData != "" {
		userShortcut = filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", AppName+".lnk")
	}
	return Paths{
		InstallDir:       dir,
		ExePath:          filepath.Join(dir, ExeName),
		ShortcutPath:     filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs", AppName+".lnk"),
		UserShortcutPath: userShortcut,
	}
}

// SamePath reports whether two paths point at the same file. Windows paths are
// compared case-insensitively.
func SamePath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	absA, absB = filepath.Clean(absA), filepath.Clean(absB)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(absA, absB)
	}
	return absA == absB
}

// IsInstalled reports whether the installed executable exists.
func IsInstalled(paths Paths) bool {
	if paths.ExePath == "" {
		return false
	}
	info, err := os.Stat(paths.ExePath)
	return err == nil && !info.IsDir()
}

// Install copies sourceExe to paths.ExePath and creates the Start Menu
// shortcut. It is safe to call when sourceExe already is the installed binary:
// the copy is skipped and only the shortcut is repaired.
func Install(sourceExe string, paths Paths) error {
	sourceExe = strings.TrimSpace(sourceExe)
	if sourceExe == "" {
		return fmt.Errorf("kaynak çalıştırılabilir dosya yolu boş")
	}
	if strings.TrimSpace(paths.InstallDir) == "" || strings.TrimSpace(paths.ExePath) == "" {
		return fmt.Errorf("kurulum dizini tanımlı değil")
	}
	sourceInfo, err := os.Stat(sourceExe)
	if err != nil {
		return fmt.Errorf("kaynak uygulama okunamadı: %w", err)
	}
	if sourceInfo.IsDir() {
		return fmt.Errorf("kaynak yol bir dizin: %s", filepath.Base(sourceExe))
	}
	sourceAbs, err := filepath.Abs(sourceExe)
	if err != nil {
		return fmt.Errorf("kaynak yol çözümlenemedi: %w", err)
	}
	targetAbs, err := filepath.Abs(paths.ExePath)
	if err != nil {
		return fmt.Errorf("hedef yol çözümlenemedi: %w", err)
	}
	if err := os.MkdirAll(paths.InstallDir, 0o755); err != nil {
		return fmt.Errorf("kurulum dizini oluşturulamadı: %w", err)
	}

	if !SamePath(sourceAbs, targetAbs) {
		if err := copyAtomic(sourceAbs, targetAbs); err != nil {
			return err
		}
	}
	if strings.TrimSpace(paths.ShortcutPath) != "" {
		if err := EnsureShortcut(paths.ShortcutPath, targetAbs); err != nil {
			return fmt.Errorf("Başlat Menüsü kısayolu oluşturulamadı: %w", err)
		}
	}
	// The common shortcut is now the single Start Menu entry for this machine.
	// Remove a per-user shortcut created by an earlier portable launch.
	if strings.TrimSpace(paths.UserShortcutPath) != "" {
		_ = os.Remove(paths.UserShortcutPath)
	}
	return nil
}

// EnsureShortcut creates or updates a Start Menu shortcut for targetExe at
// shortcutPath. It is used for both the common installed shortcut and the
// per-user shortcut that keeps the portable app discoverable by Windows Search.
func EnsureShortcut(shortcutPath, targetExe string) error {
	shortcutPath = strings.TrimSpace(shortcutPath)
	targetExe = strings.TrimSpace(targetExe)
	if shortcutPath == "" {
		return fmt.Errorf("kısayol yolu boş olamaz")
	}
	if targetExe == "" {
		return fmt.Errorf("kısayol hedefi boş olamaz")
	}
	targetAbs, err := filepath.Abs(targetExe)
	if err != nil {
		return fmt.Errorf("kısayol hedefi çözümlenemedi: %w", err)
	}
	info, err := os.Stat(targetAbs)
	if err != nil {
		return fmt.Errorf("kısayol hedefi okunamadı: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("kısayol hedefi bir dizin")
	}
	if err := os.MkdirAll(filepath.Dir(shortcutPath), 0o755); err != nil {
		return fmt.Errorf("kısayol dizini oluşturulamadı: %w", err)
	}
	if err := createShortcut(shortcutPath, targetAbs, filepath.Dir(targetAbs)); err != nil {
		return fmt.Errorf("kısayol oluşturulamadı: %w", err)
	}
	return nil
}

func copyAtomic(sourcePath, targetPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("kaynak uygulama açılamadı: %w", err)
	}
	defer source.Close()

	dir := filepath.Dir(targetPath)
	temp, err := os.CreateTemp(dir, ".kalyxdns-install-*.tmp")
	if err != nil {
		return fmt.Errorf("geçici kurulum dosyası oluşturulamadı: %w", err)
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()

	if _, err := io.Copy(temp, source); err != nil {
		_ = temp.Close()
		return fmt.Errorf("uygulama kopyalanamadı: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("kopya diske yazılamadı: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("kopya kapatılamadı: %w", err)
	}
	if err := os.Chmod(tempPath, 0o755); err != nil {
		return fmt.Errorf("kopya izinleri ayarlanamadı: %w", err)
	}
	existed := false
	if _, err := os.Stat(targetPath); err == nil {
		existed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("hedef dosya denetlenemedi: %w", err)
	}
	if err := os.Rename(tempPath, targetPath); err != nil {
		if existed {
			return fmt.Errorf("kurulu uygulama güncellenemedi (dosya çalışıyorsa kapatın): %w", err)
		}
		return fmt.Errorf("uygulama hedefe taşınamadı: %w", err)
	}
	cleanup = false
	return nil
}
