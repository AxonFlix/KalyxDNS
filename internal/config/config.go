// Package config defines the persisted configuration model for KalyxDNS and
// provides loading, normalisation and atomic saving helpers.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

const (
	// Version is the current on-disk configuration schema version.
	Version = 1

	// ConfigFileName is the file name used inside the data directory.
	ConfigFileName = "kalyxdns.config.json"
	// StateFileName is the network state file name used inside the data directory.
	StateFileName = "kalyxdns.state.json"
	// LogFileName is the application log file name used inside the data directory.
	LogFileName = "kalyxdns.log"
)

// Protocol identifies the wire protocol used to reach an upstream resolver.
type Protocol string

const (
	ProtocolDoH Protocol = "doh"
	ProtocolDoT Protocol = "dot"
	ProtocolUDP Protocol = "udp"
)

// Valid reports whether p is a supported upstream protocol.
func (p Protocol) Valid() bool {
	return p == ProtocolDoH || p == ProtocolDoT || p == ProtocolUDP
}

// ServerConfig describes one upstream DNS server.
type ServerConfig struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Protocol  Protocol `json:"protocol"`
	Address   string   `json:"address"`
	Bootstrap []string `json:"bootstrap,omitempty"`
	Enabled   bool     `json:"enabled"`
}

// Clone returns a deep copy of the server configuration.
func (s ServerConfig) Clone() ServerConfig {
	out := s
	out.Bootstrap = append([]string(nil), s.Bootstrap...)
	return out
}

// RuleAction identifies what the rule engine should do with a matching query.
type RuleAction string

const (
	RuleAuto   RuleAction = "auto"
	RuleServer RuleAction = "server"
	RuleBlock  RuleAction = "block"
)

// Valid reports whether a is a supported rule action.
func (a RuleAction) Valid() bool {
	return a == RuleAuto || a == RuleServer || a == RuleBlock
}

// BlockMode selects how blocked queries are answered.
const (
	BlockNXDOMAIN = "nxdomain"
	BlockEmpty    = "empty"
)

// Rule is one priority-ordered domain routing rule.
type Rule struct {
	ID        string     `json:"id"`
	Pattern   string     `json:"pattern"`
	Action    RuleAction `json:"action"`
	ServerID  string     `json:"server_id,omitempty"`
	BlockMode string     `json:"block_mode,omitempty"`
	Priority  int        `json:"priority"`
	Enabled   bool       `json:"enabled"`
}

// Clone returns a deep copy of the rule.
func (r Rule) Clone() Rule { return r }

// Settings contains user-adjustable runtime options. All durations are stored
// in seconds or milliseconds explicitly in the field name.
type Settings struct {
	AutoApplyDNS     bool   `json:"auto_apply_dns"`
	FilterAAAA       bool   `json:"filter_aaaa"`
	RTTIntervalSec   int    `json:"rtt_interval_sec"`
	CacheSize        int    `json:"cache_size"`
	MinTTLSec        int    `json:"min_ttl_sec"`
	MaxTTLSec        int    `json:"max_ttl_sec"`
	ServeStale       bool   `json:"serve_stale"`
	StaleTTLSec      int    `json:"stale_ttl_sec"`
	HedgeMs          int    `json:"hedge_ms"`
	QueryTimeoutMs   int    `json:"query_timeout_ms"`
	StartWithWindows bool   `json:"start_with_windows"`
	Language         string `json:"language"`
}

// Network contains listener settings that only take effect after a restart.
type Network struct {
	ListenAddr   string `json:"listen_addr"`
	FallbackAddr string `json:"fallback_addr"`
	ListenIPv6   bool   `json:"listen_ipv6"`
	APIPort      int    `json:"api_port"`
}

// Config is the complete persisted configuration.
type Config struct {
	Version  int            `json:"version"`
	Servers  []ServerConfig `json:"servers"`
	Rules    []Rule         `json:"rules"`
	Settings Settings       `json:"settings"`
	Network  Network        `json:"network"`
}

// Clone returns a deep copy of c.
func (c Config) Clone() Config {
	out := c
	out.Servers = make([]ServerConfig, len(c.Servers))
	for i, s := range c.Servers {
		out.Servers[i] = s.Clone()
	}
	out.Rules = make([]Rule, len(c.Rules))
	copy(out.Rules, c.Rules)
	return out
}

// DefaultServers returns an empty resolver list. KalyxDNS never preconfigures
// upstream resolvers; users add their own DoH, DoT or UDP servers manually.
func DefaultServers() []ServerConfig {
	return []ServerConfig{}
}

// DefaultSettings returns the built-in runtime defaults.
func DefaultSettings() Settings {
	return Settings{
		AutoApplyDNS:     false,
		FilterAAAA:       false,
		RTTIntervalSec:   15,
		CacheSize:        5000,
		MinTTLSec:        30,
		MaxTTLSec:        3600,
		ServeStale:       true,
		StaleTTLSec:      43200,
		HedgeMs:          300,
		QueryTimeoutMs:   4000,
		StartWithWindows: false,
		Language:         "auto",
	}
}

// DefaultNetwork returns the built-in listener defaults.
func DefaultNetwork() Network {
	return Network{
		ListenAddr:   "127.0.0.1:53",
		FallbackAddr: "127.0.0.1:5353",
		ListenIPv6:   true,
		APIPort:      19850,
	}
}

// Defaults returns a complete default configuration.
func Defaults() Config {
	return Config{
		Version:  Version,
		Servers:  DefaultServers(),
		Rules:    []Rule{},
		Settings: DefaultSettings(),
		Network:  DefaultNetwork(),
	}
}

// ConfigPath returns the configuration file path for a data directory.
func ConfigPath(dataDir string) string { return filepath.Join(dataDir, ConfigFileName) }

// StatePath returns the network state file path for a data directory.
func StatePath(dataDir string) string { return filepath.Join(dataDir, StateFileName) }

// LogPath returns the application log path for a data directory.
func LogPath(dataDir string) string { return filepath.Join(dataDir, LogFileName) }

// NewID returns a short, random, prefixed identifier.
func NewID(prefix string) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s_%x", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(b)
}

func lookupField(fields map[string]json.RawMessage, name string) (json.RawMessage, bool) {
	if raw, ok := fields[name]; ok {
		return raw, true
	}
	for key, raw := range fields {
		if strings.EqualFold(key, name) {
			return raw, true
		}
	}
	return nil, false
}

// Load reads the configuration at path. Missing files yield defaults. Missing
// top-level, settings and network fields inherit default values, while explicit
// server/rule entries are decoded into zero-valued structs (so an omitted
// per-server bootstrap list can never borrow bootstrap data from another
// server). The default server list is empty. Unknown fields are ignored. The
// returned warnings describe sanitisation that was necessary on a hand-edited
// file.
func Load(path string) (Config, []string, error) {
	cfg := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil, nil
		}
		return cfg, nil, fmt.Errorf("config read: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Defaults(), nil, fmt.Errorf("config parse: %w", err)
	}
	if raw, ok := lookupField(fields, "version"); ok {
		if err := json.Unmarshal(raw, &cfg.Version); err != nil {
			return Defaults(), nil, fmt.Errorf("config parse (version): %w", err)
		}
	}
	if raw, ok := lookupField(fields, "servers"); ok {
		var servers []ServerConfig
		if err := json.Unmarshal(raw, &servers); err != nil {
			return Defaults(), nil, fmt.Errorf("config parse (servers): %w", err)
		}
		// null/missing keeps the (empty) default list; an explicit [] is
		// likewise an empty server list.
		if servers != nil {
			cfg.Servers = servers
		}
	}
	if raw, ok := lookupField(fields, "rules"); ok {
		var rules []Rule
		if err := json.Unmarshal(raw, &rules); err != nil {
			return Defaults(), nil, fmt.Errorf("config parse (rules): %w", err)
		}
		cfg.Rules = rules
	}
	if raw, ok := lookupField(fields, "settings"); ok {
		settings := DefaultSettings()
		if err := json.Unmarshal(raw, &settings); err != nil {
			return Defaults(), nil, fmt.Errorf("config parse (settings): %w", err)
		}
		cfg.Settings = settings
	}
	if raw, ok := lookupField(fields, "network"); ok {
		network := DefaultNetwork()
		if err := json.Unmarshal(raw, &network); err != nil {
			return Defaults(), nil, fmt.Errorf("config parse (network): %w", err)
		}
		cfg.Network = network
	}
	warnings := Sanitize(&cfg)
	return cfg, warnings, nil
}

// Save atomically writes cfg as indented JSON to path.
func Save(path string, cfg Config) error {
	cfg.Version = Version
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config encode: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".kalyxdns-config-*.tmp")
	if err != nil {
		return fmt.Errorf("config temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("config write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("config sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("config close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("config replace: %w", err)
	}
	return nil
}

// Sanitize repairs and normalises a configuration in place. It is deliberately
// forgiving so that hand-edited files never stop the service from starting.
func Sanitize(cfg *Config) []string {
	var warnings []string
	cfg.Version = Version
	if cfg.Rules == nil {
		cfg.Rules = []Rule{}
	}

	seenIDs := make(map[string]bool, len(cfg.Servers))
	servers := make([]ServerConfig, 0, len(cfg.Servers))
	for i, s := range cfg.Servers {
		if strings.TrimSpace(s.ID) == "" || seenIDs[s.ID] {
			s.ID = NewID("srv")
		}
		normalized, err := SanitizeServer(s)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("servers[%d] (%q) atlandı: %v", i, s.Name, err))
			continue
		}
		seenIDs[normalized.ID] = true
		servers = append(servers, normalized)
	}
	cfg.Servers = servers

	names := make(map[string]bool, len(cfg.Servers))
	unique := cfg.Servers[:0]
	for _, s := range cfg.Servers {
		key := strings.ToLower(s.Name)
		if names[key] {
			// Rename duplicates rather than deleting user data.
			base := s.Name
			for n := 2; ; n++ {
				candidate := fmt.Sprintf("%s (%d)", base, n)
				if !names[strings.ToLower(candidate)] {
					warnings = append(warnings, fmt.Sprintf("sunucu adı tekilleştirildi: %q -> %q", base, candidate))
					s.Name = candidate
					break
				}
			}
		}
		names[strings.ToLower(s.Name)] = true
		unique = append(unique, s)
	}
	cfg.Servers = unique

	warnings = append(warnings, sanitizeSettings(&cfg.Settings)...)

	if netw, err := NormalizeNetwork(cfg.Network); err != nil {
		warnings = append(warnings, "ağ ayarları geçersiz, varsayılanlara dönüldü: "+err.Error())
		cfg.Network = DefaultNetwork()
	} else {
		cfg.Network = netw
	}
	return warnings
}

func normalizeLanguageSetting(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "tr":
		return "tr"
	case "en":
		return "en"
	default:
		return "auto"
	}
}

func sanitizeSettings(s *Settings) []string {
	var warnings []string
	rawLanguage := strings.TrimSpace(s.Language)
	s.Language = normalizeLanguageSetting(rawLanguage)
	if rawLanguage != "" && !strings.EqualFold(rawLanguage, s.Language) {
		warnings = append(warnings, fmt.Sprintf("language=%q desteklenmiyor, auto yapıldı", rawLanguage))
	}
	clamp := func(name string, value *int, min, max int) {
		if *value < min {
			warnings = append(warnings, fmt.Sprintf("%s=%d çok küçük, %d yapıldı", name, *value, min))
			*value = min
		} else if *value > max {
			warnings = append(warnings, fmt.Sprintf("%s=%d çok büyük, %d yapıldı", name, *value, max))
			*value = max
		}
	}
	clamp("rtt_interval_sec", &s.RTTIntervalSec, 3, 3600)
	clamp("cache_size", &s.CacheSize, 100, 200000)
	clamp("min_ttl_sec", &s.MinTTLSec, 0, 86400)
	clamp("max_ttl_sec", &s.MaxTTLSec, 1, 604800)
	if s.MaxTTLSec < s.MinTTLSec {
		warnings = append(warnings, "max_ttl_sec < min_ttl_sec, max_ttl_sec yükseltildi")
		s.MaxTTLSec = s.MinTTLSec
		if s.MaxTTLSec == 0 {
			s.MaxTTLSec = 1
			s.MinTTLSec = 1
		}
	}
	clamp("stale_ttl_sec", &s.StaleTTLSec, 60, 604800)
	clamp("query_timeout_ms", &s.QueryTimeoutMs, 500, 15000)
	clamp("hedge_ms", &s.HedgeMs, 50, 5000)
	if s.HedgeMs >= s.QueryTimeoutMs {
		s.HedgeMs = s.QueryTimeoutMs - 50
		if s.HedgeMs < 50 {
			s.HedgeMs = 50
			s.QueryTimeoutMs = 100
		}
		s.QueryTimeoutMs = maxInt(s.QueryTimeoutMs, 500)
	}
	return warnings
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// NormalizeSettings validates runtime settings supplied through the API.
func NormalizeSettings(in Settings) (Settings, error) {
	out := in
	out.Language = normalizeLanguageSetting(out.Language)
	if out.RTTIntervalSec < 3 || out.RTTIntervalSec > 3600 {
		return out, fmt.Errorf("RTT kontrol sıklığı 3-3600 saniye aralığında olmalıdır")
	}
	if out.CacheSize < 100 || out.CacheSize > 200000 {
		return out, fmt.Errorf("önbellek boyutu 100-200000 kayıt aralığında olmalıdır")
	}
	if out.MinTTLSec < 0 || out.MinTTLSec > 86400 {
		return out, fmt.Errorf("minimum TTL 0-86400 saniye aralığında olmalıdır")
	}
	if out.MaxTTLSec < 1 || out.MaxTTLSec > 604800 {
		return out, fmt.Errorf("maksimum TTL 1-604800 saniye aralığında olmalıdır")
	}
	if out.MaxTTLSec < out.MinTTLSec {
		return out, fmt.Errorf("maksimum TTL, minimum TTL'den küçük olamaz")
	}
	if out.StaleTTLSec < 60 || out.StaleTTLSec > 604800 {
		return out, fmt.Errorf("bayat kayıt ömrü 60-604800 saniye aralığında olmalıdır")
	}
	if out.QueryTimeoutMs < 500 || out.QueryTimeoutMs > 15000 {
		return out, fmt.Errorf("sorgu zaman aşımı 500-15000 ms aralığında olmalıdır")
	}
	if out.HedgeMs < 50 || out.HedgeMs > 5000 {
		return out, fmt.Errorf("hedge eşiği 50-5000 ms aralığında olmalıdır")
	}
	if out.HedgeMs >= out.QueryTimeoutMs {
		return out, fmt.Errorf("hedge eşiği sorgu zaman aşımından küçük olmalıdır")
	}
	return out, nil
}

// NormalizeNetwork validates and canonicalises listener settings.
func NormalizeNetwork(in Network) (Network, error) {
	out := in
	listen, err := normalizeLoopbackEndpoint(in.ListenAddr, "127.0.0.1:53")
	if err != nil {
		return out, fmt.Errorf("dinleme adresi: %w", err)
	}
	fallback, err := normalizeLoopbackEndpoint(in.FallbackAddr, "127.0.0.1:5353")
	if err != nil {
		return out, fmt.Errorf("yedek dinleme adresi: %w", err)
	}
	if listen == fallback {
		return out, fmt.Errorf("birincil ve yedek dinleme adresleri aynı olamaz")
	}
	if in.APIPort < 1024 || in.APIPort > 65535 {
		return out, fmt.Errorf("arayüz portu 1024-65535 aralığında olmalıdır")
	}
	out.ListenAddr = listen
	out.FallbackAddr = fallback
	return out, nil
}

func normalizeLoopbackEndpoint(raw, def string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = def
	}
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		return "", fmt.Errorf("host:port biçiminde olmalı (%q)", raw)
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return "", fmt.Errorf("geçersiz port (%q)", port)
	}
	switch strings.ToLower(host) {
	case "localhost":
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("yalnızca loopback adresine bağlanabilir (127.0.0.1 veya [::1])")
	}
	if ip.To4() != nil {
		host = ip.To4().String()
	} else {
		host = ip.String()
	}
	return net.JoinHostPort(host, strconv.Itoa(portNum)), nil
}

// SanitizeServer validates and normalises a single upstream server config.
func SanitizeServer(s ServerConfig) (ServerConfig, error) {
	var err error
	s.ID = strings.TrimSpace(s.ID)
	if s.ID == "" {
		s.ID = NewID("srv")
	}
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return s, fmt.Errorf("sunucu adı boş olamaz")
	}
	if len([]rune(s.Name)) > 80 {
		return s, fmt.Errorf("sunucu adı en fazla 80 karakter olabilir")
	}
	s.Protocol = Protocol(strings.ToLower(strings.TrimSpace(string(s.Protocol))))
	if !s.Protocol.Valid() {
		return s, fmt.Errorf("desteklenmeyen protokol %q (doh, dot veya udp)", s.Protocol)
	}
	bootstrap, err := NormalizeBootstrap(s.Bootstrap)
	if err != nil {
		return s, err
	}
	s.Bootstrap = bootstrap
	s.Address = strings.TrimSpace(s.Address)
	if s.Address == "" {
		return s, fmt.Errorf("sunucu adresi boş olamaz")
	}
	switch s.Protocol {
	case ProtocolDoH:
		s.Address, err = sanitizeDoHAddress(s.Address, s.Bootstrap)
	case ProtocolDoT:
		s.Address, err = sanitizeEndpoint(s.Address, "853", s.Bootstrap)
	case ProtocolUDP:
		s.Address, err = sanitizeEndpoint(s.Address, "53", s.Bootstrap)
	}
	if err != nil {
		return s, err
	}
	return s, nil
}

// NormalizeBootstrap accepts IPs supplied as separate values, comma separated
// lists or whitespace separated lists, validates them and removes duplicates.
func NormalizeBootstrap(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool)
	for _, value := range values {
		fields := strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
		})
		for _, field := range fields {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			ip := net.ParseIP(strings.Trim(field, "[]"))
			if ip == nil {
				return nil, fmt.Errorf("bootstrap IP geçersiz: %q", field)
			}
			norm := ip.String()
			if seen[norm] {
				continue
			}
			seen[norm] = true
			out = append(out, norm)
		}
	}
	if len(out) > 8 {
		return nil, fmt.Errorf("en fazla 8 bootstrap IP girilebilir")
	}
	return out, nil
}

func sanitizeDoHAddress(raw string, bootstrap []string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("DoH adresi ayrıştırılamadı: %v", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("DoH adresi https:// ile başlamalıdır")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("DoH adresinde alan adı eksik")
	}
	if u.User != nil {
		return "", fmt.Errorf("DoH adresinde kullanıcı bilgisi kullanılamaz")
	}
	if u.Fragment != "" {
		return "", fmt.Errorf("DoH adresinde # bölümü kullanılamaz")
	}
	if u.Path == "" {
		return "", fmt.Errorf("DoH adresinde yol eksik (örn. /dns-query)")
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return "", fmt.Errorf("DoH portu geçersiz: %q", port)
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() == nil {
			host = "[" + ip.String() + "]"
		} else {
			host = ip.String()
		}
	} else {
		ascii, err := normalizeHostname(host)
		if err != nil {
			return "", fmt.Errorf("DoH alan adı: %w", err)
		}
		host = ascii
		if len(bootstrap) == 0 {
			return "", fmt.Errorf("alan adına bağlanmak için en az bir bootstrap IP gerekli (döngüsüz çözümleme)")
		}
	}
	if u.Port() != "" {
		u.Host = net.JoinHostPort(strings.Trim(host, "[]"), u.Port())
	} else {
		u.Host = host
	}
	u.Scheme = "https"
	return u.String(), nil
}

func sanitizeEndpoint(raw, defaultPort string, bootstrap []string) (string, error) {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	for _, prefix := range []string{"tls://", "dot://", "udp://", "dns://"} {
		if strings.HasPrefix(lower, prefix) {
			raw = raw[len(prefix):]
			break
		}
	}
	raw = strings.TrimRight(raw, "/")
	if raw == "" {
		return "", fmt.Errorf("sunucu adresi boş olamaz")
	}
	host, port := "", defaultPort
	if ip := net.ParseIP(strings.Trim(raw, "[]")); ip != nil {
		host = ip.String()
	} else {
		h, p, err := net.SplitHostPort(raw)
		if err != nil {
			if strings.Contains(err.Error(), "missing port") {
				host = raw
			} else {
				return "", fmt.Errorf("adres host:port biçiminde olmalı: %v", err)
			}
		} else {
			host, port = h, p
		}
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return "", fmt.Errorf("port geçersiz: %q", port)
	}
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	} else {
		ascii, err := normalizeHostname(host)
		if err != nil {
			return "", err
		}
		host = ascii
		if len(bootstrap) == 0 {
			return "", fmt.Errorf("alan adına bağlanmak için en az bir bootstrap IP gerekli (döngüsüz çözümleme)")
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(portNum)), nil
}

func normalizeHostname(host string) (string, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return "", fmt.Errorf("alan adı boş olamaz")
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", fmt.Errorf("geçersiz alan adı %q: %v", host, err)
	}
	ascii = strings.ToLower(ascii)
	if len(ascii) > 253 {
		return "", fmt.Errorf("alan adı çok uzun")
	}
	for _, label := range strings.Split(ascii, ".") {
		if label == "" || len(label) > 63 {
			return "", fmt.Errorf("geçersiz alan adı etiketi %q", label)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("alan adı etiketi tire ile başlayamaz/bitemez: %q", label)
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return "", fmt.Errorf("alan adı etiketi geçersiz karakter içeriyor: %q", label)
			}
		}
	}
	return ascii, nil
}

// SplitHostPortDefault is a helper for parsing host[:port] values with a
// default port. It also accepts bare IPv6 literals.
func SplitHostPortDefault(raw, defaultPort string) (host, port string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("boş adres")
	}
	if ip := net.ParseIP(strings.Trim(raw, "[]")); ip != nil {
		return ip.String(), defaultPort, nil
	}
	h, p, splitErr := net.SplitHostPort(raw)
	if splitErr != nil {
		if strings.Contains(splitErr.Error(), "missing port") {
			return strings.Trim(raw, "[]"), defaultPort, nil
		}
		return "", "", splitErr
	}
	if p == "" {
		p = defaultPort
	}
	if _, err := strconv.Atoi(p); err != nil {
		return "", "", fmt.Errorf("geçersiz port %q", p)
	}
	return strings.Trim(h, "[]"), p, nil
}
