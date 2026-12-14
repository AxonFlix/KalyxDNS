package router

import (
	"strings"
	"testing"

	"github.com/AxonFlix/KalyxDNS/internal/config"
)

func TestMatchesPatterns(t *testing.T) {
	tests := []struct {
		pattern string
		name    string
		want    bool
	}{
		{"discord.com", "discord.com", true},
		{"discord.com", "DISCORD.COM.", true},
		{"discord.com", "www.discord.com", false},
		{"discord.com", "notdiscord.com", false},
		{"*.discord.com", "discord.com", true},
		{"*.discord.com", "www.discord.com", true},
		{"*.discord.com", "a.b.discord.com", true},
		{"*.discord.com", "notdiscord.com", false},
		{"*.discord.com", "discord.com.evil.test", false},
		{"ads*.example.com", "ads.example.com", true},
		{"ads*.example.com", "ads1.example.com", true},
		{"ads*.example.com", "ads.foo.example.com", true},
		{"ads*.example.com", "example.com", false},
		{"ads*.example.com", "bad.example.com", false},
		{"*", "anything.example", true},
		{"*.example.com", "example.com", true},
		{"*.example.com", "deep.sub.example.com", true},
		{"*.example.com", "badexample.com", false},
		{"bücher.example", "xn--bcher-kva.example", true},
		{"api.*.example.com", "api.eu.example.com", true},
		{"api.*.example.com", "api.example.com", false},
	}
	for _, tc := range tests {
		got, err := Matches(tc.pattern, tc.name)
		if err != nil {
			t.Errorf("Matches(%q, %q) error = %v", tc.pattern, tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}

func TestNormalizePattern(t *testing.T) {
	got, err := NormalizePattern("  *.Discord.COM. ")
	if err != nil || got != "*.discord.com" {
		t.Errorf("NormalizePattern() = %q, %v; want *.discord.com", got, err)
	}
	got, err = NormalizePattern("bücher.example")
	if err != nil || got != "xn--bcher-kva.example" {
		t.Errorf("IDN NormalizePattern() = %q, %v", got, err)
	}
	wildcardIDN, err := NormalizePattern("*.bücher.example")
	if err != nil || wildcardIDN != "*.xn--bcher-kva.example" {
		t.Errorf("wildcard IDN NormalizePattern() = %q, %v", wildcardIDN, err)
	}
	for _, bad := range []string{"", "  ", ".example.com", "example..com", "bad pattern.com", "bad/pattern.com", "*bücher*.example"} {
		if _, err := NormalizePattern(bad); err == nil {
			t.Errorf("NormalizePattern(%q) succeeded, want error", bad)
		}
	}
}

func TestEnginePriorityAndDisabled(t *testing.T) {
	rules := []config.Rule{
		{ID: "broad", Pattern: "*.example.com", Action: config.RuleBlock, BlockMode: config.BlockNXDOMAIN, Priority: 20, Enabled: true},
		{ID: "specific", Pattern: "api.example.com", Action: config.RuleAuto, Priority: 10, Enabled: true},
		{ID: "disabled", Pattern: "api.example.com", Action: config.RuleBlock, Priority: 1, Enabled: false},
		{ID: "global", Pattern: "*", Action: config.RuleServer, ServerID: "srv1", Priority: 30, Enabled: true},
	}
	engine, err := New(rules)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if engine.Count() != 3 {
		t.Errorf("Count() = %d, want 3", engine.Count())
	}
	match, ok := engine.Match("api.example.com.")
	if !ok || match.Rule.ID != "specific" {
		t.Errorf("api match = %+v, %v; want specific", match, ok)
	}
	match, ok = engine.Match("www.example.com")
	if !ok || match.Rule.ID != "broad" {
		t.Errorf("broad match = %+v, %v; want broad", match, ok)
	}
	match, ok = engine.Match("elsewhere.test")
	if !ok || match.Rule.ID != "global" {
		t.Errorf("global match = %+v, %v; want global", match, ok)
	}
	ordered := engine.Rules()
	if len(ordered) != len(rules) || ordered[0].ID != "disabled" || ordered[1].ID != "specific" {
		t.Errorf("rules not priority ordered: %+v", ordered)
	}
}

func TestEngineSetRulesIsAtomic(t *testing.T) {
	engine, err := New([]config.Rule{{ID: "one", Pattern: "*.example.com", Action: config.RuleBlock, BlockMode: config.BlockEmpty, Priority: 1, Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetRules([]config.Rule{{ID: "bad", Pattern: "bad pattern", Action: config.RuleAuto, Priority: 1, Enabled: true}}); err == nil {
		t.Fatal("SetRules with invalid pattern succeeded")
	}
	if _, ok := engine.Match("x.example.com"); !ok {
		t.Errorf("previous rules were lost after failed SetRules")
	}
	if err := engine.SetRules(nil); err != nil {
		t.Fatalf("SetRules(nil) error = %v", err)
	}
	if _, ok := engine.Match("x.example.com"); ok {
		t.Errorf("old rule still matched after replacing with empty set")
	}
}

func TestValidateRule(t *testing.T) {
	servers := []config.ServerConfig{
		{ID: "srv1", Name: "One", Protocol: config.ProtocolUDP, Address: "1.1.1.1:53", Enabled: true},
		{ID: "srv2", Name: "Two", Protocol: config.ProtocolUDP, Address: "8.8.8.8:53", Enabled: false},
	}
	valid, err := ValidateRule(config.Rule{Pattern: " *.Example.com. ", Action: "server", ServerID: "srv1", BlockMode: "empty", Enabled: true}, servers)
	if err != nil {
		t.Fatalf("valid server rule error = %v", err)
	}
	if valid.Pattern != "*.example.com" || valid.Action != config.RuleServer || valid.BlockMode != "" || valid.ServerID != "srv1" {
		t.Errorf("normalized rule = %+v", valid)
	}
	valid, err = ValidateRule(config.Rule{Pattern: "blocked.test", Action: config.RuleBlock, ServerID: "srv1", Enabled: true}, servers)
	if err != nil {
		t.Fatalf("block rule error = %v", err)
	}
	if valid.BlockMode != config.BlockNXDOMAIN || valid.ServerID != "" {
		t.Errorf("block defaults wrong: %+v", valid)
	}
	valid, err = ValidateRule(config.Rule{Pattern: "*.test", Action: config.RuleAuto, ServerID: "srv1", BlockMode: "empty", Enabled: true}, servers)
	if err != nil {
		t.Fatalf("auto rule error = %v", err)
	}
	if valid.ServerID != "" || valid.BlockMode != "" {
		t.Errorf("auto rule should clear target fields: %+v", valid)
	}

	invalid := []config.Rule{
		{Pattern: "", Action: config.RuleAuto},
		{Pattern: "x.test", Action: "drop"},
		{Pattern: "x.test", Action: config.RuleServer},
		{Pattern: "x.test", Action: config.RuleServer, ServerID: "missing"},
		{Pattern: "x.test", Action: config.RuleBlock, BlockMode: "refused"},
		{Pattern: "bad pattern", Action: config.RuleAuto},
	}
	for i, rule := range invalid {
		if _, err := ValidateRule(rule, servers); err == nil {
			t.Errorf("invalid rule %d accepted: %+v", i, rule)
		}
	}
}

func TestSanitizeRules(t *testing.T) {
	cfg := &config.Config{
		Servers: []config.ServerConfig{{ID: "srv1", Name: "One", Protocol: config.ProtocolUDP, Address: "1.1.1.1:53", Enabled: true}},
		Rules: []config.Rule{
			{Pattern: "late.test", Action: config.RuleAuto, Priority: 50, Enabled: true},
			{Pattern: "bad pattern", Action: config.RuleBlock, Priority: 1, Enabled: true},
			{ID: "dup", Pattern: "first.test", Action: config.RuleBlock, Priority: 20, Enabled: true},
			{ID: "dup", Pattern: "second.test", Action: config.RuleServer, ServerID: "srv1", Priority: 5, Enabled: true},
			{Pattern: "zero.test", Action: config.RuleAuto, Priority: 0, Enabled: true},
			{Pattern: "missing-target.test", Action: config.RuleServer, ServerID: "missing", Priority: 3, Enabled: true},
		},
	}
	warnings := SanitizeRules(cfg)
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v, want 2", warnings)
	}
	if len(cfg.Rules) != 4 {
		t.Fatalf("valid rules = %+v, want 4", cfg.Rules)
	}
	wantOrder := []string{"second.test", "first.test", "late.test", "zero.test"}
	for i, want := range wantOrder {
		if cfg.Rules[i].Pattern != want {
			t.Errorf("rule[%d] = %s, want %s", i, cfg.Rules[i].Pattern, want)
		}
		if cfg.Rules[i].Priority != i+1 {
			t.Errorf("rule[%d] priority = %d, want %d", i, cfg.Rules[i].Priority, i+1)
		}
		if cfg.Rules[i].ID == "" {
			t.Errorf("rule[%d] missing ID", i)
		}
	}
	if cfg.Rules[0].ID == cfg.Rules[1].ID {
		t.Errorf("duplicate rule IDs were not regenerated")
	}
	if _, err := New(cfg.Rules); err != nil {
		t.Errorf("sanitized rules do not compile: %v", err)
	}
}

func TestEngineNewErrors(t *testing.T) {
	cases := [][]config.Rule{
		{{Pattern: "bad pattern", Action: config.RuleAuto, Priority: 1, Enabled: true}},
		{{Pattern: "x.test", Action: "nope", Priority: 1, Enabled: true}},
		{{Pattern: "x.test", Action: config.RuleServer, Priority: 1, Enabled: true}},
		{{Pattern: "x.test", Action: config.RuleBlock, BlockMode: "bogus", Priority: 1, Enabled: true}},
	}
	for i, rules := range cases {
		if _, err := New(rules); err == nil {
			t.Errorf("case %d: New() succeeded, want error", i)
		}
	}
}

func TestMatchesError(t *testing.T) {
	if _, err := Matches("bad pattern", "x.test"); err == nil {
		t.Errorf("Matches with invalid pattern succeeded")
	}
	if ok, err := Matches("*.example.com", "."); err != nil || ok {
		t.Errorf("root query should not match wildcard: %v, %v", ok, err)
	}
	if !strings.HasPrefix(warningsString([]string{"x"}), "x") {
		t.Fatal("sanity helper failed")
	}
}

func warningsString(v []string) string { return strings.Join(v, ",") }
