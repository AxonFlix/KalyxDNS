// Package datadir resolves and prepares the application data directory.
//
// The preferred directory is always tried first. If it cannot be created or
// written (for example because of restricted permissions, a locked/read-only
// leftover directory or a security product), a sibling fallback directory and
// finally an isolated temporary directory are tried. System DNS takeover is
// disabled by the application while such a fallback is active.
package datadir

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/AxonFlix/KalyxDNS/internal/privacy"
)

var errNotDirectory = errors.New("hedef bir dosya, dizin değil")

// Attempt is one directory that was tried while resolving the data directory.
// Path is intentionally unexported: callers only receive the masked Label and
// the sanitized Error text.
type Attempt struct {
	path      string
	Label     string
	Error     string
	Selected  bool
	Temporary bool
}

// Resolution is the result of a successful data-directory lookup.
type Resolution struct {
	Dir            string
	Requested      string
	Label          string
	RequestedLabel string
	Fallback       bool
	Temporary      bool
	Reason         string
	Attempts       []Attempt
}

// Error is returned when no writable data directory could be prepared. Its
// message is safe to show in a dialog: paths are masked and the text explains
// each attempted location, the likely causes and the next steps.
type Error struct {
	RequestedLabel string
	Attempts       []Attempt
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("KalyxDNS veri dizinini açamadı.\n\nDenenen konumlar:\n")
	if len(e.Attempts) == 0 {
		b.WriteString("  • (deneme kaydı yok)\n")
	}
	for _, attempt := range e.Attempts {
		suffix := ""
		if attempt.Temporary {
			suffix = " (geçici)"
		}
		reason := attempt.Error
		if reason == "" {
			reason = "bilinmeyen hata"
		}
		fmt.Fprintf(&b, "  • %s%s — %s\n", attempt.Label, suffix, reason)
	}
	b.WriteString("\nOlası nedenler:\n")
	b.WriteString("  • Klasör izinleri veya sahipliği kullanıcı hesabına yazma izni vermiyor olabilir.\n")
	b.WriteString("  • Klasör salt okunur ya da başka bir işlem tarafından kilitlenmiş olabilir.\n")
	b.WriteString("  • Windows Defender Denetimli klasör erişimi veya antivirüs yazılımı engelliyor olabilir.\n")
	b.WriteString("  • Uygulama kısıtlı bir kullanıcı token'ı ile çalıştırılıyor olabilir.\n")
	b.WriteString("\nYapabilecekleriniz:\n")
	b.WriteString("  1. KalyxDNS.exe dosyasını sağ tık → Yönetici olarak çalıştır ile açın.\n")
	b.WriteString("  2. %LOCALAPPDATA%\\KalyxDNS klasörünü kontrol edin; salt okunur veya kilitli ise yeniden adlandırıp uygulamayı tekrar başlatın.\n")
	b.WriteString("  3. Windows Defender Denetimli klasör erişimi ve antivirüs engellerini kontrol edin.\n")
	b.WriteString("  4. Yazılabilir bir dizin için KalyxDNS.exe --data-dir <dizin> veya KALYXDNS_DATA_DIR ortam değişkenini kullanın.\n")
	return b.String()
}

type candidate struct {
	path      string
	temporary bool
}

type ensureFunc func(path string, perm fs.FileMode) error

// Resolve prepares the requested data directory and falls back safely if it
// cannot be used.
func Resolve(requested string) (*Resolution, error) {
	return resolve(requested, os.TempDir(), ensureWritableDirectory)
}

func resolve(requested, tempBase string, ensure ensureFunc) (*Resolution, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return nil, errors.New("veri dizini yolu belirtilmedi")
	}
	abs, err := filepath.Abs(requested)
	if err != nil {
		return nil, fmt.Errorf("veri dizini yolu çözümlenemedi: %s", privacy.MaskText(err.Error()))
	}
	requested = filepath.Clean(abs)
	redactor := privacy.NewEnvironmentRedactor()
	candidates := buildCandidates(requested, tempBase)
	attempts := make([]Attempt, 0, len(candidates))
	attemptLabels := make([]string, 0, len(candidates))
	for _, item := range candidates {
		label := redactor.PathLabel(item.path)
		attempt := Attempt{
			path:      item.path,
			Label:     label,
			Temporary: item.temporary,
		}
		perm := fs.FileMode(0o755)
		if item.temporary {
			perm = 0o700
		}
		if ensureErr := ensure(item.path, perm); ensureErr != nil {
			attempt.Error = describeCause(ensureErr)
			attempts = append(attempts, attempt)
			attemptLabels = append(attemptLabels, fmt.Sprintf("%s (%s)", label, attempt.Error))
			continue
		}
		attempt.Selected = true
		attempts = append(attempts, attempt)
		res := &Resolution{
			Dir:            item.path,
			Requested:      requested,
			Label:          label,
			RequestedLabel: redactor.PathLabel(requested),
			Fallback:       item.path != requested,
			Temporary:      item.temporary,
			Attempts:       attempts,
		}
		if res.Fallback {
			selectedNote := "kalıcı alternatif"
			if item.temporary {
				selectedNote = "geçici"
			}
			res.Reason = fmt.Sprintf("%s kullanılamadı; %s kullanılıyor (%s)",
				strings.Join(attemptLabels, ", "), label, selectedNote)
		}
		return res, nil
	}
	return nil, &Error{
		RequestedLabel: redactor.PathLabel(requested),
		Attempts:       attempts,
	}
}

func buildCandidates(requested, tempBase string) []candidate {
	candidates := make([]candidate, 0, 3)
	seen := make(map[string]bool)
	add := func(path string, temporary bool) {
		path = filepath.Clean(path)
		key := strings.ToLower(path)
		if path == "" || seen[key] {
			return
		}
		seen[key] = true
		candidates = append(candidates, candidate{path: path, temporary: temporary})
	}
	add(requested, false)

	base := filepath.Base(requested)
	parent := filepath.Dir(requested)
	if base != "" && base != "." && base != string(filepath.Separator) && parent != "" {
		add(filepath.Join(parent, base+"-fallback"), false)
	}

	tempBase = strings.TrimSpace(tempBase)
	if tempBase != "" {
		sum := sha256.Sum256([]byte(strings.ToLower(requested)))
		name := "KalyxDNS-" + hex.EncodeToString(sum[:4])
		add(filepath.Join(tempBase, name), true)
	}
	return candidates
}

func ensureWritableDirectory(path string, perm fs.FileMode) error {
	info, err := os.Lstat(path)
	if err == nil {
		if !info.IsDir() {
			return errNotDirectory
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	} else {
		if err := os.MkdirAll(path, perm); err != nil {
			return err
		}
		info, err = os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errNotDirectory
		}
	}

	probe, err := os.CreateTemp(path, ".kalyxdns-yazma-testi-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_, writeErr := probe.WriteString("kalyxdns")
	closeErr := probe.Close()
	removeErr := os.Remove(name)
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if removeErr != nil {
		return removeErr
	}
	return nil
}

func describeCause(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errNotDirectory) {
		return "hedef bir dosya, dizin değil"
	}
	if text, ok := platformErrorText(err); ok {
		return text
	}
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "erişim engellendi"
	case errors.Is(err, fs.ErrNotExist):
		return "dizin yolu bulunamadı"
	case errors.Is(err, fs.ErrExist):
		return "hedef zaten mevcut veya çakışıyor"
	case errors.Is(err, fs.ErrInvalid):
		return "geçersiz dizin adı"
	}
	cause := rootCause(err)
	text := strings.TrimSpace(cause.Error())
	if text == "" {
		return "bilinmeyen hata"
	}
	return privacy.MaskText(text)
}

// rootCause removes path-bearing wrapper errors so that error reports never
// include a raw directory path. Unknown reasons are still returned, masked by
// privacy.MaskText.
func rootCause(err error) error {
	for {
		switch wrapped := err.(type) {
		case *os.PathError:
			err = wrapped.Err
		case *os.LinkError:
			err = wrapped.Err
		case *os.SyscallError:
			err = wrapped.Err
		default:
			return err
		}
	}
}
