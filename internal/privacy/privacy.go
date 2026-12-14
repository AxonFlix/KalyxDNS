// Package privacy masks user-profile and system paths in logs, error reports
// and UI-facing diagnostics. It replaces known environment roots (for example
// %LOCALAPPDATA%) with environment-variable labels while keeping the remaining
// relative path readable.
package privacy

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Root describes one directory prefix and its display label.
type Root struct {
	Path  string
	Label string
}

type replacement struct {
	pattern *regexp.Regexp
	label   string
}

// Redactor replaces configured root prefixes in arbitrary text.
type Redactor struct {
	replacements []replacement
}

var (
	defaultOnce     sync.Once
	defaultRedactor *Redactor
)

// EnvironmentRoots builds the current environment-based root list. Longer
// roots are sorted before shorter ones so that e.g. %TEMP% wins over
// %LOCALAPPDATA% for paths inside it.
func EnvironmentRoots() []Root {
	specs := []struct {
		env   string
		label string
	}{
		{"LOCALAPPDATA", "%LOCALAPPDATA%"},
		{"APPDATA", "%APPDATA%"},
		{"TEMP", "%TEMP%"},
		{"TMP", "%TMP%"},
		{"USERPROFILE", "%USERPROFILE%"},
		{"ProgramFiles(x86)", "%ProgramFiles(x86)%"},
		{"ProgramW6432", "%ProgramW6432%"},
		{"ProgramFiles", "%ProgramFiles%"},
		{"ProgramData", "%ProgramData%"},
	}
	roots := make([]Root, 0, len(specs)+1)
	for _, spec := range specs {
		if value := strings.Trim(strings.TrimSpace(os.Getenv(spec.env)), `"`); value != "" {
			roots = append(roots, Root{Path: value, Label: spec.label})
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		roots = append(roots, Root{Path: home, Label: "%USERPROFILE%"})
	}
	return roots
}

// NewEnvironmentRedactor builds a redactor from the current environment.
func NewEnvironmentRedactor() *Redactor {
	return NewRedactor(EnvironmentRoots())
}

// NewRedactor builds a redactor from explicit roots. Roots are deduplicated
// case-insensitively and longer roots are tried first.
func NewRedactor(roots []Root) *Redactor {
	items := make([]Root, 0, len(roots))
	for _, root := range roots {
		clean := strings.TrimRight(filepath.Clean(strings.Trim(strings.TrimSpace(root.Path), `"`)), `\/`)
		if clean == "" || len(clean) < 3 || strings.TrimSpace(root.Label) == "" {
			continue
		}
		items = append(items, Root{Path: clean, Label: root.Label})
	}
	sort.SliceStable(items, func(i, j int) bool { return len(items[i].Path) > len(items[j].Path) })
	seen := make(map[string]bool, len(items))
	redactor := &Redactor{}
	for _, item := range items {
		key := strings.ToLower(item.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		pattern, err := regexp.Compile("(?i)" + regexp.QuoteMeta(item.Path))
		if err != nil {
			continue
		}
		redactor.replacements = append(redactor.replacements, replacement{pattern: pattern, label: item.Label})
	}
	return redactor
}

// Apply replaces all configured roots in text.
func (r *Redactor) Apply(text string) string {
	if r == nil {
		return text
	}
	for _, item := range r.replacements {
		text = item.pattern.ReplaceAllString(text, item.label)
	}
	return text
}

// PathLabel returns a display label for a path. Empty paths become an em dash.
func (r *Redactor) PathLabel(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "—"
	}
	return r.Apply(trimmed)
}

// MaskText masks known environment roots in arbitrary text.
func MaskText(text string) string {
	return defaultEnvironmentRedactor().Apply(text)
}

// MaskPath returns a display label for a path.
func MaskPath(path string) string {
	return defaultEnvironmentRedactor().PathLabel(path)
}

func defaultEnvironmentRedactor() *Redactor {
	defaultOnce.Do(func() {
		defaultRedactor = NewEnvironmentRedactor()
	})
	return defaultRedactor
}
