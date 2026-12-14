// Package router implements priority ordered domain rules with exact,
// subdomain-wildcard and embedded-wildcard matching.
package router

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"golang.org/x/net/idna"
)

// Match is returned when a query name matches a rule. Rule is stored sorted
// first, so the highest priority matching rule wins.
type Match struct {
	Rule config.Rule
}

type compiledRule struct {
	rule config.Rule
	re   *regexp.Regexp
}

// Engine is a concurrency-safe, compiled rule set.
type Engine struct {
	mu    sync.RWMutex
	rules []compiledRule
}

// New compiles rules into an engine. Rules are sorted by ascending Priority,
// preserving input order for equal priorities.
func New(rules []config.Rule) (*Engine, error) {
	compiled, err := compileRules(rules)
	if err != nil {
		return nil, err
	}
	return &Engine{rules: compiled}, nil
}

// SetRules replaces the complete rule set atomically. On error the previous
// rule set remains active.
func (e *Engine) SetRules(rules []config.Rule) error {
	compiled, err := compileRules(rules)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.rules = compiled
	e.mu.Unlock()
	return nil
}

// Match returns the first (highest priority) enabled rule matching qname.
func (e *Engine) Match(qname string) (Match, bool) {
	name := normalizeQueryName(qname)
	if name == "" {
		return Match{}, false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, cr := range e.rules {
		if !cr.rule.Enabled {
			continue
		}
		if cr.re.MatchString(name) {
			return Match{Rule: cr.rule}, true
		}
	}
	return Match{}, false
}

// Count returns the number of enabled rules.
func (e *Engine) Count() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	n := 0
	for _, cr := range e.rules {
		if cr.rule.Enabled {
			n++
		}
	}
	return n
}

// Rules returns a copy of the compiled rules in priority order.
func (e *Engine) Rules() []config.Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]config.Rule, len(e.rules))
	for i, cr := range e.rules {
		out[i] = cr.rule
	}
	return out
}

func compileRules(rules []config.Rule) ([]compiledRule, error) {
	sorted := make([]config.Rule, len(rules))
	copy(sorted, rules)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Priority < sorted[j].Priority })
	out := make([]compiledRule, 0, len(sorted))
	for i, r := range sorted {
		pattern, re, err := CompilePattern(r.Pattern)
		if err != nil {
			return nil, fmt.Errorf("kural %q (öncelik %d): %w", r.Pattern, r.Priority, err)
		}
		r.Pattern = pattern
		if !r.Action.Valid() {
			return nil, fmt.Errorf("kural %q: geçersiz hedef %q", pattern, r.Action)
		}
		if r.Action == config.RuleBlock {
			if r.BlockMode == "" {
				r.BlockMode = config.BlockNXDOMAIN
			}
			if r.BlockMode != config.BlockNXDOMAIN && r.BlockMode != config.BlockEmpty {
				return nil, fmt.Errorf("kural %q: geçersiz blok modu %q", pattern, r.BlockMode)
			}
		} else {
			r.BlockMode = ""
		}
		if r.Action == config.RuleServer && strings.TrimSpace(r.ServerID) == "" {
			return nil, fmt.Errorf("kural %q: sunucu hedefi seçilmedi", pattern)
		}
		if r.Action == config.RuleAuto {
			r.ServerID = ""
		}
		// Preserve stable order for equal priority; visible priorities are
		// normalised by the service layer.
		out = append(out, compiledRule{rule: r, re: re})
		_ = i
	}
	return out, nil
}

// NormalizePattern validates a domain pattern and returns its canonical
// lower-case/IDNA ASCII form without a trailing dot.
//
// Supported forms:
//   - exact:       example.com
//   - subdomains:  *.discord.com  (also matches discord.com itself)
//   - wildcards:   *discord*, ads*.example.com, * (matches everything)
func NormalizePattern(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	p = strings.TrimSuffix(p, ".")
	if p == "" {
		return "", fmt.Errorf("desen boş olamaz")
	}
	if len(p) > 320 {
		return "", fmt.Errorf("desen çok uzun")
	}
	labels := strings.Split(strings.ToLower(p), ".")
	out := make([]string, 0, len(labels))
	for _, label := range labels {
		if label == "" {
			return "", fmt.Errorf("desende boş etiket var")
		}
		if strings.Contains(label, "*") {
			for _, r := range label {
				if r > 127 {
					return "", fmt.Errorf("joker karakter içeren etiketler ASCII olmalıdır: %q", label)
				}
			}
		} else if hasNonASCII(label) {
			ascii, err := idna.Lookup.ToASCII(label)
			if err != nil {
				return "", fmt.Errorf("IDN etiketi geçersiz %q: %v", label, err)
			}
			label = strings.ToLower(ascii)
		}
		if label == "" || len(label) > 63 {
			return "", fmt.Errorf("etiket uzunluğu geçersiz: %q", label)
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '*' {
				continue
			}
			return "", fmt.Errorf("desen geçersiz karakter içeriyor: %q", label)
		}
		out = append(out, label)
	}
	normalized := strings.Join(out, ".")
	if len(normalized) > 253 {
		return "", fmt.Errorf("desen 253 karakterden uzun olamaz")
	}
	return normalized, nil
}

// CompilePattern validates and compiles a domain pattern.
func CompilePattern(raw string) (string, *regexp.Regexp, error) {
	normalized, err := NormalizePattern(raw)
	if err != nil {
		return "", nil, err
	}
	body := normalized
	prefix := "^"
	if strings.HasPrefix(body, "*.") {
		prefix = `^(?:.+\.)?`
		body = body[2:]
	}
	var b strings.Builder
	b.WriteString(prefix)
	for _, r := range body {
		if r == '*' {
			b.WriteString(".*")
		} else {
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return "", nil, fmt.Errorf("desen derlenemedi: %w", err)
	}
	return normalized, re, nil
}

// Matches reports whether a single rule pattern matches qname. This helper is
// primarily useful for validation and tests.
func Matches(pattern, qname string) (bool, error) {
	_, re, err := CompilePattern(pattern)
	if err != nil {
		return false, err
	}
	name := normalizeQueryName(qname)
	if name == "" {
		return false, nil
	}
	return re.MatchString(name), nil
}

func normalizeQueryName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimSuffix(name, ".")
	return name
}

func hasNonASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

// ValidateRule normalises and validates a rule against the configured server
// list. It does not assign a priority; the service layer manages ordering.
func ValidateRule(r config.Rule, servers []config.ServerConfig) (config.Rule, error) {
	pattern, err := NormalizePattern(r.Pattern)
	if err != nil {
		return r, err
	}
	r.Pattern = pattern
	r.ID = strings.TrimSpace(r.ID)
	r.Action = config.RuleAction(strings.ToLower(strings.TrimSpace(string(r.Action))))
	if !r.Action.Valid() {
		return r, fmt.Errorf("geçersiz kural hedefi %q (auto, server veya block)", r.Action)
	}
	r.ServerID = strings.TrimSpace(r.ServerID)
	r.BlockMode = strings.ToLower(strings.TrimSpace(r.BlockMode))
	switch r.Action {
	case config.RuleAuto:
		r.ServerID = ""
		r.BlockMode = ""
	case config.RuleServer:
		if r.ServerID == "" {
			return r, fmt.Errorf("sunucu hedefi için bir sunucu seçmelisiniz")
		}
		found := false
		for _, s := range servers {
			if s.ID == r.ServerID {
				found = true
				break
			}
		}
		if !found {
			return r, fmt.Errorf("hedef sunucu bulunamadı: %s", r.ServerID)
		}
		r.BlockMode = ""
	case config.RuleBlock:
		r.ServerID = ""
		if r.BlockMode == "" {
			r.BlockMode = config.BlockNXDOMAIN
		}
		if r.BlockMode != config.BlockNXDOMAIN && r.BlockMode != config.BlockEmpty {
			return r, fmt.Errorf("geçersiz blok modu %q (nxdomain veya empty)", r.BlockMode)
		}
	}
	if _, _, err := CompilePattern(r.Pattern); err != nil {
		return r, err
	}
	return r, nil
}

// SanitizeRules validates persisted rules, drops invalid entries with a
// warning, assigns missing IDs, orders them by priority and renumbers
// priorities to 1..n.
func SanitizeRules(cfg *config.Config) []string {
	var warnings []string
	seen := make(map[string]bool)
	valid := make([]config.Rule, 0, len(cfg.Rules))
	for i, r := range cfg.Rules {
		if strings.TrimSpace(r.ID) == "" || seen[strings.TrimSpace(r.ID)] {
			r.ID = config.NewID("rule")
		}
		normalized, err := ValidateRule(r, cfg.Servers)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("rules[%d] atlandı: %v", i, err))
			continue
		}
		seen[normalized.ID] = true
		valid = append(valid, normalized)
	}
	sort.SliceStable(valid, func(i, j int) bool {
		pi, pj := valid[i].Priority, valid[j].Priority
		if pi <= 0 {
			pi = int(^uint(0) >> 1)
		}
		if pj <= 0 {
			pj = int(^uint(0) >> 1)
		}
		return pi < pj
	})
	for i := range valid {
		valid[i].Priority = i + 1
	}
	cfg.Rules = valid
	return warnings
}
