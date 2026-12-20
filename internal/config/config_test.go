package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	cfg := Defaults()
	if cfg.Version != Version {
		t.Fatalf("version = %d, want %d", cfg.Version, Version)
	}
	if cfg.Servers == nil || len(cfg.Servers) != 0 {
		t.Fatalf("default server list = %#v, want an explicit empty list", cfg.Servers)
	}
	if cfg.Settings.RTTIntervalSec != 15 || cfg.Settings.CacheSize != 5000 || !cfg.Settings.ServeStale {
		t.Errorf("unexpected default settings: %+v", cfg.Settings)
	}
	if cfg.Network.ListenAddr != "127.0.0.1:53" || cfg.Network.FallbackAddr != "127.0.0.1:5353" || cfg.Network.APIPort != 19850 || !cfg.Network.ListenIPv6 {
		t.Errorf("unexpected default network: %+v", cfg.Network)
	}
	if len(cfg.Rules) != 0 {
		t.Errorf("default rules = %v, want empty", cfg.Rules)
	}
}

func TestSanitizeServerValid(t *testing.T) {
	tests := []struct {
		name      string
		in        ServerConfig
		wantAddr  string
		wantProto Protocol
		wantBoot  string
	}{
		{
			name:      "doh hostname with bootstrap dedupe",
			in:        ServerConfig{Name: " Test DoH ", Protocol: "DOH", Address: " https://dns.example.com/dns-query ", Bootstrap: []string{"1.1.1.1, 1.0.0.1", "1.1.1.1"}, Enabled: true},
			wantAddr:  "https://dns.example.com/dns-query",
			wantProto: ProtocolDoH,
			wantBoot:  "1.1.1.1,1.0.0.1",
		},
		{
			name:      "doh IP needs no bootstrap",
			in:        ServerConfig{Name: "IP DoH", Protocol: ProtocolDoH, Address: "https://1.1.1.1/dns-query"},
			wantAddr:  "https://1.1.1.1/dns-query",
			wantProto: ProtocolDoH,
		},
		{
			name:      "doh IPv6 gets brackets",
			in:        ServerConfig{Name: "V6 DoH", Protocol: ProtocolDoH, Address: "https://[2606:4700:4700::1111]/dns-query"},
			wantAddr:  "https://[2606:4700:4700::1111]/dns-query",
			wantProto: ProtocolDoH,
		},
		{
			name:      "dot hostname default port",
			in:        ServerConfig{Name: "DoT", Protocol: "dot", Address: "tls://dns.quad9.net", Bootstrap: []string{"9.9.9.9"}},
			wantAddr:  "dns.quad9.net:853",
			wantProto: ProtocolDoT,
			wantBoot:  "9.9.9.9",
		},
		{
			name:      "dot IP default port",
			in:        ServerConfig{Name: "DoT IP", Protocol: ProtocolDoT, Address: "9.9.9.9"},
			wantAddr:  "9.9.9.9:853",
			wantProto: ProtocolDoT,
		},
		{
			name:      "udp IPv6 literal",
			in:        ServerConfig{Name: "UDP v6", Protocol: "udp", Address: "[::1]"},
			wantAddr:  "[::1]:53",
			wantProto: ProtocolUDP,
		},
		{
			name:      "udp explicit port",
			in:        ServerConfig{Name: "UDP", Protocol: "UDP", Address: "1.1.1.1:5353"},
			wantAddr:  "1.1.1.1:5353",
			wantProto: ProtocolUDP,
		},
		{
			name:      "udp hostname with bootstrap",
			in:        ServerConfig{Name: "UDP host", Protocol: ProtocolUDP, Address: "dns.example.com:53", Bootstrap: []string{"8.8.8.8"}},
			wantAddr:  "dns.example.com:53",
			wantProto: ProtocolUDP,
			wantBoot:  "8.8.8.8",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SanitizeServer(tc.in)
			if err != nil {
				t.Fatalf("SanitizeServer() error = %v", err)
			}
			if got.Address != tc.wantAddr || got.Protocol != tc.wantProto {
				t.Errorf("got protocol/address %s %s, want %s %s", got.Protocol, got.Address, tc.wantProto, tc.wantAddr)
			}
			if strings.Join(got.Bootstrap, ",") != tc.wantBoot {
				t.Errorf("bootstrap = %v, want %s", got.Bootstrap, tc.wantBoot)
			}
			if got.ID == "" {
				t.Errorf("expected generated ID")
			}
			if strings.TrimSpace(got.Name) != got.Name || got.Name == "" {
				t.Errorf("name not normalised: %q", got.Name)
			}
		})
	}
}

func TestSanitizeServerInvalid(t *testing.T) {
	tests := []struct {
		name string
		in   ServerConfig
		want string
	}{
		{"empty name", ServerConfig{Protocol: ProtocolUDP, Address: "1.1.1.1"}, "adı"},
		{"invalid protocol", ServerConfig{Name: "X", Protocol: "tcp", Address: "1.1.1.1"}, "protokol"},
		{"doh http", ServerConfig{Name: "X", Protocol: ProtocolDoH, Address: "http://dns.example.com/dns-query", Bootstrap: []string{"1.1.1.1"}}, "https"},
		{"doh no bootstrap", ServerConfig{Name: "X", Protocol: ProtocolDoH, Address: "https://dns.example.com/dns-query"}, "bootstrap"},
		{"doh no path", ServerConfig{Name: "X", Protocol: ProtocolDoH, Address: "https://dns.example.com", Bootstrap: []string{"1.1.1.1"}}, "yol"},
		{"doh bad port", ServerConfig{Name: "X", Protocol: ProtocolDoH, Address: "https://dns.example.com:99999/dns-query", Bootstrap: []string{"1.1.1.1"}}, "port"},
		{"dot no bootstrap", ServerConfig{Name: "X", Protocol: ProtocolDoT, Address: "dns.example.com:853"}, "bootstrap"},
		{"udp no bootstrap", ServerConfig{Name: "X", Protocol: ProtocolUDP, Address: "dns.example.com:53"}, "bootstrap"},
		{"bad bootstrap", ServerConfig{Name: "X", Protocol: ProtocolUDP, Address: "1.1.1.1:53", Bootstrap: []string{"nope"}}, "bootstrap"},
		{"bad port", ServerConfig{Name: "X", Protocol: ProtocolUDP, Address: "1.1.1.1:70000"}, "port"},
		{"too many bootstrap", ServerConfig{Name: "X", Protocol: ProtocolUDP, Address: "dns.example.com", Bootstrap: []string{"1.1.1.1", "1.1.1.2", "1.1.1.3", "1.1.1.4", "1.1.1.5", "1.1.1.6", "1.1.1.7", "1.1.1.8", "1.1.1.9"}}, "8"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SanitizeServer(tc.in); err == nil {
				t.Fatalf("SanitizeServer() succeeded, want error")
			} else if !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Errorf("error = %q, want to contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestLoadMissingAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)
	cfg, warnings, err := Load(path)
	if err != nil {
		t.Fatalf("Load(missing) error = %v", err)
	}
	if len(warnings) != 0 || len(cfg.Servers) != 0 {
		t.Fatalf("Load(missing) = %d warnings, %d servers", len(warnings), len(cfg.Servers))
	}

	cfg.Settings.FilterAAAA = true
	cfg.Settings.AutoApplyDNS = true
	cfg.Settings.RTTIntervalSec = 20
	cfg.Rules = []Rule{{ID: "rule_1", Pattern: "*.example.com", Action: RuleAuto, Priority: 1, Enabled: true}}
	cfg.Network.APIPort = 19999
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, warnings, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if !loaded.Settings.FilterAAAA || !loaded.Settings.AutoApplyDNS || loaded.Settings.RTTIntervalSec != 20 {
		t.Errorf("settings round trip mismatch: %+v", loaded.Settings)
	}
	if loaded.Network.APIPort != 19999 {
		t.Errorf("api port = %d, want 19999", loaded.Network.APIPort)
	}
	if len(loaded.Rules) != 1 || loaded.Rules[0].Pattern != "*.example.com" {
		t.Errorf("rules round trip mismatch: %+v", loaded.Rules)
	}
}

func TestLoadOverlayDefaultsAndSanitize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)
	raw := `{
	  "servers": [
	    {"id":"one","name":"Local","protocol":"udp","address":"1.1.1.1","enabled":true},
	    {"id":"bad","name":"Broken","protocol":"doh","address":"http://x/dns-query","enabled":true}
	  ],
	  "settings": {"filter_aaaa": true, "cache_size": 999999},
	  "network": {"api_port": 1234}
	}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "Local" {
		t.Fatalf("servers = %+v, want only Local", cfg.Servers)
	}
	if cfg.Servers[0].Address != "1.1.1.1:53" {
		t.Errorf("address = %q, want canonical 1.1.1.1:53", cfg.Servers[0].Address)
	}
	if len(cfg.Servers[0].Bootstrap) != 0 {
		t.Errorf("explicit server inherited bootstrap from built-in defaults: %v", cfg.Servers[0].Bootstrap)
	}
	if !cfg.Settings.FilterAAAA {
		t.Errorf("filter_aaaa not loaded")
	}
	if cfg.Settings.RTTIntervalSec != 15 || cfg.Settings.CacheSize != 200000 {
		t.Errorf("overlay/clamp settings = %+v", cfg.Settings)
	}
	if cfg.Network.APIPort != 1234 || cfg.Network.ListenAddr != "127.0.0.1:53" {
		t.Errorf("network overlay = %+v", cfg.Network)
	}
	if len(warnings) < 2 {
		t.Errorf("expected sanitisation warnings, got %v", warnings)
	}
	if FindWarning(warnings, "bad") == "" && FindWarning(warnings, "servers[1]") == "" {
		t.Errorf("expected warning about dropped invalid server, got %v", warnings)
	}
}

func FindWarning(warnings []string, substring string) string {
	for _, w := range warnings {
		if strings.Contains(w, substring) {
			return w
		}
	}
	return ""
}

func TestLoadDoesNotInheritPerServerDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), ConfigFileName)
	// The DoH hostname lacks bootstrap. It must be rejected instead of
	// inheriting bootstrap data from another server.
	raw := `{"servers":[
	  {"id":"x","name":"No Bootstrap","protocol":"doh","address":"https://dns.example.com/dns-query","enabled":true},
	  {"id":"y","name":"Good UDP","protocol":"udp","address":"9.9.9.9","enabled":true}
	]}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.Servers) != 1 || cfg.Servers[0].ID != "y" {
		t.Fatalf("servers = %+v, want only the valid UDP server", cfg.Servers)
	}
	if len(cfg.Servers[0].Bootstrap) != 0 {
		t.Errorf("UDP server inherited bootstrap: %v", cfg.Servers[0].Bootstrap)
	}
	if len(warnings) == 0 || !strings.Contains(strings.Join(warnings, " "), "No Bootstrap") {
		t.Errorf("expected warning for the dropped DoH server, got %v", warnings)
	}
}

func TestLoadExplicitEmptyAndNullCollections(t *testing.T) {
	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.config.json")
	if err := os.WriteFile(emptyPath, []byte(`{"servers":[],"rules":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := Load(emptyPath)
	if err != nil {
		t.Fatalf("Load(explicit empty) error = %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if cfg.Servers == nil || len(cfg.Servers) != 0 {
		t.Errorf("explicit empty server list was not preserved: %#v", cfg.Servers)
	}
	if cfg.Rules == nil || len(cfg.Rules) != 0 {
		t.Errorf("explicit empty rule list was not preserved: %#v", cfg.Rules)
	}
	// Missing settings fields still inherit defaults.
	if cfg.Settings.RTTIntervalSec != 15 || cfg.Network.APIPort != 19850 {
		t.Errorf("missing settings/network did not inherit defaults: %+v %+v", cfg.Settings, cfg.Network)
	}

	nullPath := filepath.Join(dir, "null.config.json")
	if err := os.WriteFile(nullPath, []byte(`{"servers":null,"settings":null,"network":null}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = Load(nullPath)
	if err != nil {
		t.Fatalf("Load(null fields) error = %v", err)
	}
	if len(cfg.Servers) != 0 {
		t.Errorf("null servers should keep the empty default list, got %d", len(cfg.Servers))
	}
}

func TestLoadPartialSettingsUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), ConfigFileName)
	if err := os.WriteFile(path, []byte(`{"settings":{"serve_stale":false,"cache_size":250},"servers":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Settings.ServeStale {
		t.Error("explicit serve_stale=false was overwritten by the default")
	}
	if cfg.Settings.CacheSize != 250 || cfg.Settings.RTTIntervalSec != 15 || cfg.Settings.HedgeMs != 300 {
		t.Errorf("partial settings merge = %+v", cfg.Settings)
	}
}

func TestLoadCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ConfigFileName)
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(path); err == nil {
		t.Fatal("Load(corrupt) succeeded, want error")
	}
}

func TestSanitizeDuplicateNamesAndNetwork(t *testing.T) {
	cfg := Config{
		Servers: []ServerConfig{
			{ID: "a", Name: "Same", Protocol: ProtocolUDP, Address: "1.1.1.1", Enabled: true},
			{ID: "b", Name: "same", Protocol: ProtocolUDP, Address: "8.8.8.8", Enabled: true},
			{ID: "a", Name: "Other", Protocol: ProtocolUDP, Address: "9.9.9.9", Enabled: true},
		},
		Settings: Settings{RTTIntervalSec: 1, CacheSize: 1, MinTTLSec: 500, MaxTTLSec: 100, StaleTTLSec: 1, HedgeMs: 10, QueryTimeoutMs: 600000},
		Network:  Network{ListenAddr: "8.8.8.8:53", FallbackAddr: "bad", APIPort: 80},
	}
	warnings := Sanitize(&cfg)
	if len(cfg.Servers) != 3 {
		t.Fatalf("servers dropped unexpectedly: %+v", cfg.Servers)
	}
	if cfg.Servers[1].Name != "same (2)" || cfg.Servers[0].ID == cfg.Servers[2].ID {
		t.Errorf("name/id dedupe failed: %+v", cfg.Servers)
	}
	if cfg.Network != DefaultNetwork() {
		t.Errorf("invalid network should reset to defaults, got %+v", cfg.Network)
	}
	if cfg.Settings.RTTIntervalSec != 3 || cfg.Settings.CacheSize != 100 || cfg.Settings.MaxTTLSec < cfg.Settings.MinTTLSec {
		t.Errorf("settings not clamped: %+v", cfg.Settings)
	}
	if cfg.Settings.QueryTimeoutMs != 15000 || cfg.Settings.HedgeMs >= cfg.Settings.QueryTimeoutMs {
		t.Errorf("timeout/hedge not clamped: %+v", cfg.Settings)
	}
	if len(warnings) == 0 {
		t.Errorf("expected warnings")
	}
}

func TestLanguageSettingNormalizes(t *testing.T) {
	cfg := Defaults()
	if cfg.Settings.Language != "auto" {
		t.Fatalf("default language = %q, want auto", cfg.Settings.Language)
	}
	cfg.Settings.Language = "TR"
	if warnings := Sanitize(&cfg); len(warnings) != 0 {
		t.Errorf("TR produced warnings: %v", warnings)
	}
	if cfg.Settings.Language != "tr" {
		t.Errorf("TR normalized to %q, want tr", cfg.Settings.Language)
	}
	cfg.Settings.Language = "de"
	if warnings := Sanitize(&cfg); len(warnings) == 0 {
		t.Error("unsupported language produced no warning")
	}
	if cfg.Settings.Language != "auto" {
		t.Errorf("unsupported language normalized to %q, want auto", cfg.Settings.Language)
	}
	settings := DefaultSettings()
	settings.Language = ""
	if normalized, err := NormalizeSettings(settings); err != nil || normalized.Language != "auto" {
		t.Errorf("NormalizeSettings(empty language) = %q, %v", normalized.Language, err)
	}
}

func TestNormalizeSettingsAndNetworkErrors(t *testing.T) {
	base := DefaultSettings()
	if _, err := NormalizeSettings(base); err != nil {
		t.Fatalf("default settings invalid: %v", err)
	}
	badSettings := []func(*Settings){
		func(s *Settings) { s.RTTIntervalSec = 2 },
		func(s *Settings) { s.CacheSize = 10 },
		func(s *Settings) { s.MinTTLSec = 100; s.MaxTTLSec = 50 },
		func(s *Settings) { s.HedgeMs = s.QueryTimeoutMs },
		func(s *Settings) { s.StaleTTLSec = 5 },
	}
	for i, mutate := range badSettings {
		s := base
		mutate(&s)
		if _, err := NormalizeSettings(s); err == nil {
			t.Errorf("bad settings case %d accepted", i)
		}
	}

	badNetworks := []Network{
		{ListenAddr: "0.0.0.0:53", FallbackAddr: "127.0.0.1:5353", ListenIPv6: true, APIPort: 19850},
		{ListenAddr: "127.0.0.1:53", FallbackAddr: "127.0.0.1:53", ListenIPv6: true, APIPort: 19850},
		{ListenAddr: "no-port", FallbackAddr: "127.0.0.1:5353", ListenIPv6: true, APIPort: 19850},
		{ListenAddr: "127.0.0.1:53", FallbackAddr: "127.0.0.1:5353", ListenIPv6: true, APIPort: 80},
	}
	for i, n := range badNetworks {
		if _, err := NormalizeNetwork(n); err == nil {
			t.Errorf("bad network case %d accepted: %+v", i, n)
		}
	}
	ok, err := NormalizeNetwork(Network{ListenAddr: "localhost:53", FallbackAddr: "127.0.0.2:5353", ListenIPv6: true, APIPort: 19850})
	if err != nil {
		t.Fatalf("NormalizeNetwork(valid) error = %v", err)
	}
	if ok.ListenAddr != "127.0.0.1:53" || ok.FallbackAddr != "127.0.0.2:5353" {
		t.Errorf("normalized network = %+v", ok)
	}
}

func TestSplitHostPortDefault(t *testing.T) {
	tests := []struct {
		in, def, host, port string
	}{
		{"dns.example.com", "853", "dns.example.com", "853"},
		{"dns.example.com:8853", "853", "dns.example.com", "8853"},
		{"1.1.1.1", "53", "1.1.1.1", "53"},
		{"[::1]:5353", "53", "::1", "5353"},
		{"2606:4700:4700::1111", "53", "2606:4700:4700::1111", "53"},
	}
	for _, tc := range tests {
		host, port, err := SplitHostPortDefault(tc.in, tc.def)
		if err != nil {
			t.Errorf("SplitHostPortDefault(%q) error = %v", tc.in, err)
			continue
		}
		if host != tc.host || port != tc.port {
			t.Errorf("SplitHostPortDefault(%q) = %s %s, want %s %s", tc.in, host, port, tc.host, tc.port)
		}
	}
	if _, _, err := SplitHostPortDefault("1.1.1.1:notaport", "53"); err == nil {
		t.Errorf("invalid port accepted")
	}
}
