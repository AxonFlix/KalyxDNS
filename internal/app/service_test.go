package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/dnsserver"
	"github.com/AxonFlix/KalyxDNS/internal/i18n"
	"github.com/AxonFlix/KalyxDNS/internal/install"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/AxonFlix/KalyxDNS/internal/privacy"
	"github.com/miekg/dns"
)

type fakeStartup struct {
	mu       sync.Mutex
	enabled  bool
	enables  int
	disables int
	err      error
	lastExe  string
	lastArgs []string
}

func (f *fakeStartup) Enable(exePath string, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enables++
	f.lastExe = exePath
	f.lastArgs = append([]string(nil), args...)
	if f.err != nil {
		return f.err
	}
	f.enabled = true
	return nil
}

func (f *fakeStartup) Disable() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disables++
	if f.err != nil {
		return f.err
	}
	f.enabled = false
	return nil
}

func (f *fakeStartup) isEnabled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.enabled
}

func startAppUpstream(t *testing.T, handler dns.Handler) string {
	t.Helper()
	var lastErr error
	for attempt := 0; attempt < 20; attempt++ {
		tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			lastErr = err
			continue
		}
		port := tcpLn.Addr().(*net.TCPAddr).Port
		udpConn, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			_ = tcpLn.Close()
			lastErr = err
			continue
		}
		started := make(chan struct{}, 2)
		notify := func() { started <- struct{}{} }
		udpSrv := &dns.Server{PacketConn: udpConn, Net: "udp", Handler: handler, NotifyStartedFunc: notify}
		tcpSrv := &dns.Server{Listener: tcpLn, Net: "tcp", Handler: handler, NotifyStartedFunc: notify}
		go func() { _ = udpSrv.ActivateAndServe() }()
		go func() { _ = tcpSrv.ActivateAndServe() }()
		for i := 0; i < 2; i++ {
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatalf("app test upstream did not start")
			}
		}
		var once sync.Once
		t.Cleanup(func() {
			once.Do(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = udpSrv.ShutdownContext(ctx)
				_ = tcpSrv.ShutdownContext(ctx)
			})
		})
		return fmt.Sprintf("127.0.0.1:%d", port)
	}
	t.Fatalf("could not start app test upstream: %v", lastErr)
	return ""
}

func appFreePort(t *testing.T) int {
	t.Helper()
	for attempt := 0; attempt < 30; attempt++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		pc, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		_ = pc.Close()
		return port
	}
	t.Fatal("could not allocate a free port")
	return 0
}

// appUpstreamHandler answers user queries from ip/ipv6 and health probes
// (example.com A) with a fixed address. Only user queries increment calls.
func appUpstreamHandler(ip, ipv6 string, calls *atomic.Int64) dns.HandlerFunc {
	return func(w dns.ResponseWriter, r *dns.Msg) {
		if len(r.Question) != 1 {
			return
		}
		q := r.Question[0]
		m := new(dns.Msg)
		m.SetReply(r)
		m.RecursionAvailable = true
		if strings.EqualFold(q.Name, "example.com.") {
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
				A:   net.ParseIP("192.0.2.254").To4(),
			})
			_ = w.WriteMsg(m)
			return
		}
		calls.Add(1)
		switch q.Qtype {
		case dns.TypeA:
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120},
				A:   net.ParseIP(ip).To4(),
			})
		case dns.TypeAAAA:
			m.Answer = append(m.Answer, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 120},
				AAAA: net.ParseIP(ipv6),
			})
		case dns.TypeANY:
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120},
				A:   net.ParseIP(ip).To4(),
			}, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 120},
				AAAA: net.ParseIP(ipv6),
			})
		}
		_ = w.WriteMsg(m)
	}
}

func appQuery(t *testing.T, addr, name string, qtype uint16, timeout time.Duration) (*dns.Msg, error) {
	t.Helper()
	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(name), qtype)
	req.Id = 0x5151
	req.RecursionDesired = true
	client := &dns.Client{Net: "udp", Timeout: timeout}
	resp, _, err := client.Exchange(req, addr)
	return resp, err
}

func appMustQuery(t *testing.T, addr, name string, qtype uint16) *dns.Msg {
	t.Helper()
	resp, err := appQuery(t, addr, name, qtype, 4*time.Second)
	if err != nil {
		t.Fatalf("query %s/%s failed: %v", name, dns.TypeToString[qtype], err)
	}
	return resp
}

func firstARecord(t *testing.T, resp *dns.Msg) string {
	t.Helper()
	for _, rr := range resp.Answer {
		if a, ok := rr.(*dns.A); ok {
			return a.A.String()
		}
	}
	t.Fatalf("no A record in %+v", resp.Answer)
	return ""
}

func firstAAAARecord(t *testing.T, resp *dns.Msg) string {
	t.Helper()
	for _, rr := range resp.Answer {
		if aaaa, ok := rr.(*dns.AAAA); ok {
			return aaaa.AAAA.String()
		}
	}
	t.Fatalf("no AAAA record in %+v", resp.Answer)
	return ""
}

func TestServiceEndToEndLifecycleOperations(t *testing.T) {
	var callsA, callsB atomic.Int64
	addrA := startAppUpstream(t, appUpstreamHandler("203.0.113.10", "2001:db8::10", &callsA))
	addrB := startAppUpstream(t, appUpstreamHandler("203.0.113.20", "2001:db8::20", &callsB))

	dir := t.TempDir()
	primaryPort := appFreePort(t)
	fallbackPort := appFreePort(t)
	for fallbackPort == primaryPort {
		fallbackPort = appFreePort(t)
	}
	cfg := config.Defaults()
	cfg.Servers = []config.ServerConfig{{
		ID: "a", Name: "Upstream A", Protocol: config.ProtocolUDP, Address: addrA, Enabled: true,
	}}
	cfg.Rules = []config.Rule{}
	cfg.Settings = config.DefaultSettings()
	cfg.Settings.RTTIntervalSec = 3600
	cfg.Settings.QueryTimeoutMs = 1500
	cfg.Settings.HedgeMs = 100
	cfg.Settings.CacheSize = 100
	cfg.Settings.MinTTLSec = 0
	cfg.Settings.MaxTTLSec = 3600
	cfg.Settings.StaleTTLSec = 600
	cfg.Network = config.Network{
		ListenAddr:   fmt.Sprintf("127.0.0.1:%d", primaryPort),
		FallbackAddr: fmt.Sprintf("127.0.0.1:%d", fallbackPort),
		ListenIPv6:   false,
		APIPort:      19867,
	}
	cfgPath := config.ConfigPath(dir)
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("save seed config: %v", err)
	}

	svc, err := New(Options{
		DataDir: dir,
		Logger:  log.New(io.Discard, "", 0),
		ExePath: filepath.Join(dir, "KalyxDNS.exe"),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	startup := &fakeStartup{}
	svc.startup = startup
	if err := svc.Init(context.Background()); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})
	if startup.disables != 1 || startup.enables != 0 || startup.isEnabled() {
		t.Errorf("initial autostart sync = enables %d disables %d enabled %v", startup.enables, startup.disables, startup.isEnabled())
	}

	state := svc.State()
	dnsAddr := state.Runtime.EffectiveDNSAddr
	if dnsAddr != cfg.Network.ListenAddr || state.Runtime.EffectiveDNSPort != primaryPort {
		t.Fatalf("effective DNS address = %s (%d), want %s", dnsAddr, state.Runtime.EffectiveDNSPort, cfg.Network.ListenAddr)
	}
	if !state.Initialized || state.Runtime.Version != Version || state.Runtime.FallbackUsed {
		t.Errorf("unexpected runtime state: %+v initialized=%v", state.Runtime, state.Initialized)
	}
	if len(state.Servers) != 1 || state.Servers[0].ID != "a" || len(state.Rules) != 0 {
		t.Fatalf("initial state = servers %+v rules %+v", state.Servers, state.Rules)
	}

	// --- Query, cache and log flow -------------------------------------
	first := appMustQuery(t, dnsAddr, "initial.test", dns.TypeA)
	if first.Rcode != dns.RcodeSuccess || firstARecord(t, first) != "203.0.113.10" {
		t.Fatalf("initial answer = %+v; service logs: %+v; callsA=%d callsB=%d servers=%+v", first, svc.Logs(0), callsA.Load(), callsB.Load(), svc.State().Servers)
	}
	if callsA.Load() != 1 {
		t.Fatalf("upstream A calls = %d, want 1", callsA.Load())
	}
	second := appMustQuery(t, dnsAddr, "initial.test", dns.TypeA)
	if second.Rcode != dns.RcodeSuccess || firstARecord(t, second) != "203.0.113.10" || callsA.Load() != 1 {
		t.Errorf("cached answer / calls = %+v / %d", second.Answer, callsA.Load())
	}
	logs := svc.Logs(0)
	if len(logs) != 2 || logs[0].Cache != logstore.OutcomeMiss || logs[1].Cache != logstore.OutcomeHit {
		t.Errorf("query logs = %+v", logs)
	}
	stats := svc.FlushCache()
	if stats.Entries != 0 {
		t.Errorf("cache entries after flush = %d", stats.Entries)
	}
	third := appMustQuery(t, dnsAddr, "initial.test", dns.TypeA)
	if firstARecord(t, third) != "203.0.113.10" || callsA.Load() != 2 {
		t.Errorf("query after flush: calls=%d", callsA.Load())
	}
	if got := svc.Logs(0); len(got) != 3 || got[2].Cache != logstore.OutcomeMiss {
		t.Errorf("log after flush = %+v", got)
	}
	lastSeq := svc.ClearLogs()
	if len(svc.Logs(0)) != 0 || svc.LastLogSeq() != lastSeq {
		t.Errorf("logs not cleared: len=%d lastSeq=%d/%d", len(svc.Logs(0)), svc.LastLogSeq(), lastSeq)
	}

	// --- Server CRUD plus rule references -------------------------------
	bServer, err := svc.AddServer(config.ServerConfig{Name: "Upstream B", Protocol: config.ProtocolUDP, Address: addrB, Enabled: true})
	if err != nil {
		t.Fatalf("AddServer(B) error = %v", err)
	}
	if bServer.ID == "" || bServer.ID == "a" {
		t.Errorf("new server ID = %q", bServer.ID)
	}
	if _, err := svc.AddServer(config.ServerConfig{Name: "upstream b", Protocol: config.ProtocolUDP, Address: addrB, Enabled: true}); err == nil {
		t.Error("duplicate server name (case-insensitive) accepted")
	}
	if got := svc.State(); len(got.Servers) != 2 {
		t.Fatalf("server count after add = %d", len(got.Servers))
	}

	blockedRule, err := svc.AddRule(config.Rule{Pattern: "blocked.test", Action: config.RuleBlock, BlockMode: config.BlockNXDOMAIN, Enabled: true})
	if err != nil {
		t.Fatalf("AddRule(blocked) error = %v", err)
	}
	if blockedRule.Priority != 1 {
		t.Errorf("blocked rule priority = %d, want 1", blockedRule.Priority)
	}
	serverRule, err := svc.AddRule(config.Rule{Pattern: "specific.test", Action: config.RuleServer, ServerID: bServer.ID, Enabled: true})
	if err != nil {
		t.Fatalf("AddRule(server) error = %v", err)
	}
	if serverRule.Priority != 2 {
		t.Errorf("server rule priority = %d, want 2", serverRule.Priority)
	}
	for _, invalid := range []config.Rule{
		{Pattern: "bad pattern", Action: config.RuleAuto, Enabled: true},
		{Pattern: "missing.test", Action: config.RuleServer, ServerID: "nope", Enabled: true},
		{Pattern: "badmode.test", Action: config.RuleBlock, BlockMode: "refuse", Enabled: true},
	} {
		if _, err := svc.AddRule(invalid); err == nil {
			t.Errorf("invalid rule accepted: %+v", invalid)
		}
	}
	if got := svc.State(); len(got.Rules) != 2 {
		t.Fatalf("rule count after invalid attempts = %d, want 2", len(got.Rules))
	}

	callsABefore, callsBBefore := callsA.Load(), callsB.Load()
	blockedResp := appMustQuery(t, dnsAddr, "blocked.test", dns.TypeA)
	if blockedResp.Rcode != dns.RcodeNameError || len(blockedResp.Answer) != 0 {
		t.Errorf("blocked response = rcode %s answers %+v", dns.RcodeToString[blockedResp.Rcode], blockedResp.Answer)
	}
	if callsA.Load() != callsABefore || callsB.Load() != callsBBefore {
		t.Errorf("blocked query reached upstream: A %d->%d B %d->%d", callsABefore, callsA.Load(), callsBBefore, callsB.Load())
	}
	specificBeforeA := callsA.Load()
	specific := appMustQuery(t, dnsAddr, "specific.test", dns.TypeA)
	if specific.Rcode != dns.RcodeSuccess || firstARecord(t, specific) != "203.0.113.20" {
		t.Errorf("specific rule answer = %+v", specific.Answer)
	}
	if callsA.Load() != specificBeforeA || callsB.Load() != 1 {
		t.Errorf("specific rule routing calls: A %d->%d B=%d, want A unchanged and B=1", specificBeforeA, callsA.Load(), callsB.Load())
	}

	// A server referenced by a rule cannot be disabled or deleted.
	if _, err := svc.UpdateServer(bServer.ID, config.ServerConfig{Name: "Upstream B", Protocol: config.ProtocolUDP, Address: addrB, Enabled: false}); err == nil || !strings.Contains(err.Error(), "kurallar") {
		t.Errorf("disabling a rule-targeted server error = %v", err)
	}
	if err := svc.DeleteServer(bServer.ID); err == nil || !strings.Contains(err.Error(), "kurallar") {
		t.Errorf("deleting a rule-targeted server error = %v", err)
	}
	if got := svc.State(); !got.Servers[1].Enabled || got.Servers[1].ID != bServer.ID {
		t.Errorf("server B changed despite rejected update: %+v", got.Servers[1])
	}

	// Re-point the rule to Auto-Best, then B can be disabled.
	if _, err := svc.UpdateRule(serverRule.ID, config.Rule{Pattern: "specific.test", Action: config.RuleAuto, Enabled: true}); err != nil {
		t.Fatalf("UpdateRule(auto) error = %v", err)
	}
	if _, err := svc.UpdateServer(bServer.ID, config.ServerConfig{Name: "Upstream B", Protocol: config.ProtocolUDP, Address: addrB, Enabled: false}); err != nil {
		t.Fatalf("disabling unused server B error = %v", err)
	}
	state = svc.State()
	if state.Servers[1].Enabled || state.Servers[1].Role != "disabled" {
		t.Errorf("server B after disable = %+v", state.Servers[1])
	}
	beforeA, beforeB := callsA.Load(), callsB.Load()
	autoResp := appMustQuery(t, dnsAddr, "specific.test", dns.TypeA)
	if autoResp.Rcode != dns.RcodeSuccess || firstARecord(t, autoResp) != "203.0.113.10" {
		t.Errorf("auto answer with B disabled = %+v", autoResp.Answer)
	}
	if callsA.Load() != beforeA+1 || callsB.Load() != beforeB {
		t.Errorf("calls with B disabled: A %d->%d B %d->%d", beforeA, callsA.Load(), beforeB, callsB.Load())
	}
	if _, err := svc.UpdateServer(bServer.ID, config.ServerConfig{Name: "Upstream B", Protocol: config.ProtocolUDP, Address: addrB, Enabled: true}); err != nil {
		t.Fatalf("re-enabling server B error = %v", err)
	}

	targetRule, err := svc.AddRule(config.Rule{Pattern: "target.test", Action: config.RuleServer, ServerID: bServer.ID, Enabled: true})
	if err != nil {
		t.Fatalf("AddRule(target) error = %v", err)
	}
	if targetRule.Priority != 3 {
		t.Errorf("target rule priority = %d, want 3", targetRule.Priority)
	}
	targetResp := appMustQuery(t, dnsAddr, "target.test", dns.TypeA)
	if firstARecord(t, targetResp) != "203.0.113.20" {
		t.Errorf("target rule answer = %+v", targetResp.Answer)
	}
	if err := svc.DeleteServer(bServer.ID); err == nil {
		t.Error("DeleteServer succeeded while target rule referenced B")
	}
	if _, err := svc.UpdateRule(targetRule.ID, config.Rule{Pattern: "target.test", Action: config.RuleAuto, Enabled: true}); err != nil {
		t.Fatalf("re-pointing target rule error = %v", err)
	}
	if err := svc.DeleteServer(bServer.ID); err != nil {
		t.Fatalf("DeleteServer after removing references error = %v", err)
	}
	if got := svc.State(); len(got.Servers) != 1 || got.Servers[0].ID != "a" {
		t.Errorf("servers after delete = %+v", got.Servers)
	}

	// --- Rule priority moves and deletes --------------------------------
	if err := svc.MoveRule(targetRule.ID, -1); err != nil {
		t.Fatalf("MoveRule up error = %v", err)
	}
	state = svc.State()
	if len(state.Rules) != 3 || state.Rules[0].ID != blockedRule.ID || state.Rules[1].ID != targetRule.ID || state.Rules[2].ID != serverRule.ID {
		t.Errorf("rule order after move up = %+v", state.Rules)
	}
	for i, rule := range state.Rules {
		if rule.Priority != i+1 {
			t.Errorf("rule[%d] priority = %d, want %d", i, rule.Priority, i+1)
		}
	}
	if err := svc.MoveRule(blockedRule.ID, -1); err != nil {
		t.Errorf("MoveRule at top boundary error = %v", err)
	}
	if got := svc.State().Rules; got[0].ID != blockedRule.ID {
		t.Errorf("top rule changed after boundary move: %+v", got)
	}
	if err := svc.MoveRule(targetRule.ID, 1); err != nil {
		t.Fatalf("MoveRule down error = %v", err)
	}
	state = svc.State()
	if state.Rules[1].ID != serverRule.ID || state.Rules[2].ID != targetRule.ID {
		t.Errorf("rule order after move down = %+v", state.Rules)
	}
	if err := svc.DeleteRule(targetRule.ID); err != nil {
		t.Fatalf("DeleteRule error = %v", err)
	}
	state = svc.State()
	if len(state.Rules) != 2 || state.Rules[0].Priority != 1 || state.Rules[1].Priority != 2 {
		t.Errorf("rules after delete = %+v", state.Rules)
	}

	// --- Settings, AAAA filter, network pending -------------------------
	baseUpdate := SettingsUpdate{
		FilterAAAA:     true,
		RTTIntervalSec: 3600,
		CacheSize:      128,
		MinTTLSec:      0,
		MaxTTLSec:      3600,
		ServeStale:     true,
		StaleTTLSec:    600,
		HedgeMs:        100,
		QueryTimeoutMs: 1500,
	}
	if err := svc.UpdateSettings(baseUpdate); err != nil {
		t.Fatalf("UpdateSettings(AAAA on) error = %v", err)
	}
	state = svc.State()
	if !state.Settings.FilterAAAA || state.Settings.CacheSize != 128 || state.Cache.MaxEntries != 128 {
		t.Errorf("settings after update = %+v cache=%+v", state.Settings, state.Cache)
	}
	beforeA = callsA.Load()
	aaaa := appMustQuery(t, dnsAddr, "v6.test", dns.TypeAAAA)
	if aaaa.Rcode != dns.RcodeSuccess || len(aaaa.Answer) != 0 {
		t.Errorf("filtered AAAA response = rcode %s answers %+v", dns.RcodeToString[aaaa.Rcode], aaaa.Answer)
	}
	if callsA.Load() != beforeA {
		t.Errorf("filtered AAAA query reached upstream")
	}
	logs = svc.Logs(0)
	if len(logs) == 0 {
		t.Fatal("no logs after filtered AAAA query")
	}
	lastLog := logs[len(logs)-1]
	if lastLog.Cache != logstore.OutcomeFilter || lastLog.QType != "AAAA" || lastLog.Domain != "v6.test" {
		t.Errorf("filtered AAAA log = %+v", lastLog)
	}

	baseUpdate.FilterAAAA = false
	if err := svc.UpdateSettings(baseUpdate); err != nil {
		t.Fatalf("UpdateSettings(AAAA off) error = %v", err)
	}
	beforeA = callsA.Load()
	aaaa = appMustQuery(t, dnsAddr, "v6.test", dns.TypeAAAA)
	if aaaa.Rcode != dns.RcodeSuccess || firstAAAARecord(t, aaaa) != "2001:db8::10" {
		t.Errorf("unfiltered AAAA answer = %+v", aaaa.Answer)
	}
	if callsA.Load() != beforeA+1 {
		t.Errorf("unfiltered AAAA upstream calls = %d, want %d", callsA.Load(), beforeA+1)
	}

	invalidUpdate := baseUpdate
	invalidUpdate.HedgeMs = 2000
	if err := svc.UpdateSettings(invalidUpdate); err == nil {
		t.Error("invalid settings (hedge >= timeout) accepted")
	}
	if got := svc.State().Settings; got.HedgeMs != 100 || got.CacheSize != 128 {
		t.Errorf("settings changed after rejected update: %+v", got)
	}

	netCfg := svc.State().Network
	netCfg.APIPort = 19868
	withNetwork := baseUpdate
	withNetwork.Network = &netCfg
	if err := svc.UpdateSettings(withNetwork); err != nil {
		t.Fatalf("UpdateSettings(network) error = %v", err)
	}
	state = svc.State()
	if !state.Runtime.NetworkPending || state.Network.APIPort != 19868 {
		t.Errorf("network pending = %v, network=%+v", state.Runtime.NetworkPending, state.Network)
	}
	if state.Runtime.EffectiveDNSAddr != dnsAddr {
		t.Errorf("runtime listener changed before restart")
	}

	// --- Start with Windows and auto DNS failure path -------------------
	if err := svc.SetStartWithWindows(true); err != nil {
		t.Fatalf("SetStartWithWindows(true) error = %v", err)
	}
	if !startup.isEnabled() || !svc.State().Settings.StartWithWindows {
		t.Errorf("autostart not enabled: fake=%v state=%+v", startup.isEnabled(), svc.State().Settings)
	}
	if err := svc.SetStartWithWindows(false); err != nil {
		t.Fatalf("SetStartWithWindows(false) error = %v", err)
	}
	if startup.isEnabled() || svc.State().Settings.StartWithWindows {
		t.Errorf("autostart not disabled")
	}

	// The test listener is on a high port, so auto-DNS must fail cleanly with
	// an explanatory error and must not claim to be desired/active.
	if err := svc.SetAutoDNS(true); err == nil {
		t.Fatal("SetAutoDNS(true) succeeded on a high DNS port")
	}
	state = svc.State()
	if state.AutoDNS.Desired || state.AutoDNS.Active {
		t.Errorf("auto DNS state changed after failed enable: %+v", state.AutoDNS)
	}
	if state.AutoDNS.Reason == "" {
		t.Errorf("auto DNS compatibility reason is empty")
	}
	if state.Settings.AutoApplyDNS {
		t.Errorf("auto DNS preference remained enabled after failure")
	}

	// --- Persistence ----------------------------------------------------
	saved, warnings, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload saved config: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("saved config required sanitisation: %v", warnings)
	}
	if len(saved.Servers) != 1 || saved.Servers[0].ID != "a" || len(saved.Rules) != 2 {
		t.Errorf("saved servers/rules = %+v / %+v", saved.Servers, saved.Rules)
	}
	if saved.Rules[0].Pattern != "blocked.test" || saved.Rules[1].Pattern != "specific.test" || saved.Rules[1].Priority != 2 {
		t.Errorf("saved rules = %+v", saved.Rules)
	}
	if saved.Settings.FilterAAAA || saved.Settings.CacheSize != 128 || saved.Settings.StartWithWindows || saved.Settings.AutoApplyDNS {
		t.Errorf("saved settings = %+v", saved.Settings)
	}
	if saved.Network.APIPort != 19868 {
		t.Errorf("saved network API port = %d, want 19868", saved.Network.APIPort)
	}

	// --- Shutdown closes the listener -----------------------------------
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = svc.Shutdown(ctx)
	cancel()
	if err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if _, queryErr := appQuery(t, dnsAddr, "after-shutdown.test", dns.TypeA, 300*time.Millisecond); queryErr == nil {
		t.Error("DNS query succeeded after Shutdown()")
	}
}

func TestInstallStartupAndElevationFlow(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source", "KalyxDNS.exe")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("KalyxDNS service test binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{
		DataDir: dir,
		Logger:  log.New(io.Discard, "", 0),
		ExePath: source,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})

	startup := &fakeStartup{}
	svc.startup = startup
	installDir := filepath.Join(dir, "Program Files", "KalyxDNS")
	svc.installPaths = install.Paths{
		InstallDir:   installDir,
		ExePath:      filepath.Join(installDir, "KalyxDNS.exe"),
		ShortcutPath: filepath.Join(dir, "Start Menu", "KalyxDNS.lnk"),
	}

	svc.isAdmin = false
	if err := svc.Install(); err == nil {
		t.Error("Install() without elevation succeeded")
	}
	svc.isAdmin = true

	state := svc.State()
	if state.Runtime.Installed || state.Runtime.RunningInstalled {
		t.Fatalf("fresh service reports installed: %+v", state.Runtime)
	}
	if state.Startup.Configured || !state.Startup.CanManage || state.Startup.Target != privacy.MaskPath(source) {
		t.Errorf("initial startup view = %+v, want unconfigured target %q", state.Startup, privacy.MaskPath(source))
	}

	if err := svc.Install(); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if _, err := os.Stat(svc.installPaths.ShortcutPath); err != nil {
		t.Errorf("install did not create shortcut: %v", err)
	}
	state = svc.State()
	if !state.Runtime.Installed || state.Runtime.RunningInstalled {
		t.Errorf("post-install runtime = installed %v runningInstalled %v", state.Runtime.Installed, state.Runtime.RunningInstalled)
	}
	if state.Startup.Target != privacy.MaskPath(svc.installPaths.ExePath) {
		t.Errorf("startup target after install = %q, want %q", state.Startup.Target, privacy.MaskPath(svc.installPaths.ExePath))
	}

	if err := svc.SetStartWithWindows(true); err != nil {
		t.Fatalf("SetStartWithWindows(true) error = %v", err)
	}
	if !startup.isEnabled() || startup.lastExe != svc.installPaths.ExePath || strings.Join(startup.lastArgs, " ") != "--minimized" {
		t.Errorf("startup task = enabled %v exe %q args %v", startup.isEnabled(), startup.lastExe, startup.lastArgs)
	}
	state = svc.State()
	if !state.Startup.Configured || !state.Settings.StartWithWindows {
		t.Errorf("startup state not persisted: view=%+v settings=%+v", state.Startup, state.Settings)
	}
	if err := svc.SetStartWithWindows(false); err != nil {
		t.Fatalf("SetStartWithWindows(false) error = %v", err)
	}
	if startup.isEnabled() {
		t.Error("startup task remained enabled after disable")
	}

	// Elevation: a failed UAC attempt must not permanently latch the guard.
	var launchExe, launchData string
	quitCh := make(chan struct{}, 1)
	svc.SetQuitRequester(func() { quitCh <- struct{}{} })
	svc.relaunch = func(exePath, dataDir string) error {
		launchExe, launchData = exePath, dataDir
		return fmt.Errorf("UAC iptal edildi")
	}
	svc.isAdmin = false
	if err := svc.RequestElevation(); err == nil {
		t.Fatal("RequestElevation() succeeded despite relaunch failure")
	}
	if launchExe != source || launchData != dir {
		t.Errorf("relaunch received exe %q data %q", launchExe, launchData)
	}

	svc.relaunch = func(exePath, dataDir string) error {
		launchExe, launchData = exePath, dataDir
		return nil
	}
	if err := svc.RequestElevation(); err != nil {
		t.Fatalf("RequestElevation() error = %v", err)
	}
	if launchExe != source || launchData != dir {
		t.Errorf("relaunch received exe %q data %q", launchExe, launchData)
	}
	select {
	case <-quitCh:
	case <-time.After(3 * time.Second):
		t.Fatal("RequestElevation() did not request a shutdown")
	}
	svc.isAdmin = true
	if err := svc.RequestElevation(); err == nil {
		t.Error("RequestElevation() succeeded when already elevated")
	}
}

func TestNewFallsBackWhenPrimaryDataDirectoryIsUnusable(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, "KalyxDNS")
	if err := os.WriteFile(primary, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{
		DataDir: primary,
		Logger:  log.New(io.Discard, "", 0),
		ExePath: filepath.Join(base, "KalyxDNS.exe"),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	svc.mu.Lock()
	svc.cfg.Settings.Language = "tr"
	svc.mu.Unlock()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})

	fallback := primary + "-fallback"
	if svc.dataDir != fallback {
		t.Errorf("active data dir = %q, want fallback %q", svc.dataDir, fallback)
	}
	if svc.cfgPath != config.ConfigPath(fallback) {
		t.Errorf("config path = %q, want %q", svc.cfgPath, config.ConfigPath(fallback))
	}
	if _, statErr := os.Stat(config.ConfigPath(fallback)); statErr != nil {
		t.Errorf("config was not saved in the fallback directory: %v", statErr)
	}
	if !svc.dataDirFallback || svc.dataDirTemporary {
		t.Errorf("fallback flags = fallback %v temporary %v", svc.dataDirFallback, svc.dataDirTemporary)
	}

	state := svc.State()
	if !state.Runtime.DataDirFallback || state.Runtime.DataDirTemporary {
		t.Errorf("runtime fallback flags = %+v", state.Runtime)
	}
	if state.Runtime.DataDir != privacy.MaskPath(fallback) {
		t.Errorf("display data dir = %q, want %q", state.Runtime.DataDir, privacy.MaskPath(fallback))
	}
	if state.Runtime.DataDirPrimary != privacy.MaskPath(primary) {
		t.Errorf("display primary data dir = %q, want %q", state.Runtime.DataDirPrimary, privacy.MaskPath(primary))
	}
	if state.Runtime.ConfigPath != privacy.MaskPath(config.ConfigPath(fallback)) {
		t.Errorf("display config path = %q, want %q", state.Runtime.ConfigPath, privacy.MaskPath(config.ConfigPath(fallback)))
	}
	if state.Runtime.DataDirReason == "" || !strings.Contains(state.Runtime.DataDirReason, "kullanılamadı") {
		t.Errorf("data dir reason = %q", state.Runtime.DataDirReason)
	}
	if len(state.Runtime.DataDirAttempts) != 2 {
		t.Fatalf("data dir attempts = %+v, want failed primary and selected fallback", state.Runtime.DataDirAttempts)
	}
	if state.Runtime.DataDirAttempts[0].Error == "" || !state.Runtime.DataDirAttempts[1].Selected {
		t.Errorf("data dir attempts = %+v", state.Runtime.DataDirAttempts)
	}
	if state.AutoDNS.Compatible || !strings.Contains(state.AutoDNS.Reason, "Yedek veri dizini") {
		t.Errorf("auto DNS compatibility = compatible %v reason %q", state.AutoDNS.Compatible, state.AutoDNS.Reason)
	}

	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("json.Marshal(state) error = %v", err)
	}
	if strings.Contains(string(encoded), base) {
		t.Errorf("state JSON leaked the raw data-directory path:\n%s", encoded)
	}

	// An elevated relaunch must retry the originally requested directory, not
	// promote the temporary fallback into a permanent --data-dir argument.
	var launchExe, launchData string
	svc.SetQuitRequester(func() {})
	svc.relaunch = func(exePath, dataDir string) error {
		launchExe, launchData = exePath, dataDir
		return nil
	}
	if err := svc.RequestElevation(); err != nil {
		t.Fatalf("RequestElevation() error = %v", err)
	}
	if launchExe == "" || launchData != primary {
		t.Errorf("relaunch target = (%q, %q), want original data dir %q", launchExe, launchData, primary)
	}
}

func TestSetLanguagePersistsAndUpdatesRuntime(t *testing.T) {
	dir := t.TempDir()
	svc, err := New(Options{DataDir: dir, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})
	if err := svc.SetLanguage("en"); err != nil {
		t.Fatalf("SetLanguage(en) error = %v", err)
	}
	state := svc.State()
	if state.Settings.Language != "en" || state.Runtime.Language != "en" {
		t.Errorf("language state = settings %q runtime %q, want en/en", state.Settings.Language, state.Runtime.Language)
	}
	saved, _, err := config.Load(config.ConfigPath(dir))
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if saved.Settings.Language != "en" {
		t.Errorf("saved language = %q, want en", saved.Settings.Language)
	}
	if err := svc.SetLanguage("tr"); err != nil {
		t.Fatalf("SetLanguage(tr) error = %v", err)
	}
	state = svc.State()
	if state.Settings.Language != "tr" || state.Runtime.Language != "tr" {
		t.Errorf("language state after tr = settings %q runtime %q", state.Settings.Language, state.Runtime.Language)
	}
	if err := svc.SetLanguage("de"); err != nil {
		t.Fatalf("SetLanguage(de) error = %v", err)
	}
	state = svc.State()
	if state.Settings.Language != "auto" || state.Runtime.Language != i18n.Resolve("auto") {
		t.Errorf("invalid language normalized to settings %q runtime %q", state.Settings.Language, state.Runtime.Language)
	}
}

func TestAutoDNSBlocksRemovingLastEnabledServer(t *testing.T) {
	newService := func(t *testing.T) (*Service, config.ServerConfig) {
		t.Helper()
		svc, err := New(Options{DataDir: t.TempDir(), Logger: log.New(io.Discard, "", 0)})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		server, err := svc.AddServer(config.ServerConfig{Name: "Only upstream", Protocol: config.ProtocolUDP, Address: "127.0.0.1:5353", Enabled: true})
		if err != nil {
			t.Fatalf("AddServer() error = %v", err)
		}
		svc.mu.Lock()
		svc.cfg.Settings.AutoApplyDNS = true
		svc.mu.Unlock()
		t.Cleanup(func() {
			svc.mu.Lock()
			svc.cfg.Settings.AutoApplyDNS = false
			svc.mu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = svc.Shutdown(ctx)
		})
		return svc, server
	}

	t.Run("disable", func(t *testing.T) {
		svc, server := newService(t)
		_, err := svc.UpdateServer(server.ID, config.ServerConfig{
			Name: server.Name, Protocol: server.Protocol, Address: server.Address, Enabled: false,
		})
		if err == nil || !strings.Contains(err.Error(), "en az bir etkin") {
			t.Fatalf("UpdateServer(disable last) error = %v, want active-server guard", err)
		}
		state := svc.State()
		if len(state.Servers) != 1 || !state.Servers[0].Enabled || !state.Settings.AutoApplyDNS {
			t.Errorf("state changed despite refused disable: servers=%+v auto=%v", state.Servers, state.Settings.AutoApplyDNS)
		}
	})

	t.Run("delete", func(t *testing.T) {
		svc, server := newService(t)
		err := svc.DeleteServer(server.ID)
		if err == nil || !strings.Contains(err.Error(), "en az bir etkin") {
			t.Fatalf("DeleteServer(last) error = %v, want active-server guard", err)
		}
		state := svc.State()
		if len(state.Servers) != 1 || !state.Settings.AutoApplyDNS {
			t.Errorf("state changed despite refused delete: servers=%+v auto=%v", state.Servers, state.Settings.AutoApplyDNS)
		}
	})
}

func TestAutoDNSCompatibilityRequiresEnabledUpstream(t *testing.T) {
	rt := dnsserver.RuntimeInfo{EffectiveAddr: "127.0.0.1:53"}
	if ok, reason := autoDNSCompatibility("tr", true, rt, false, 0); ok || !strings.Contains(reason, "sunucu") {
		t.Errorf("autoDNSCompatibility without servers = %v, %q; want false with server hint", ok, reason)
	}
	if ok, reason := autoDNSCompatibility("tr", true, rt, false, 1); !ok || reason != "" {
		t.Errorf("autoDNSCompatibility with one server = %v, %q; want true", ok, reason)
	}
	if ok, reason := autoDNSCompatibility("tr", false, rt, false, 0); ok || !strings.Contains(reason, "yönetici") {
		t.Errorf("autoDNSCompatibility for non-admin = %v, %q; want false with admin hint", ok, reason)
	}
	if ok, reason := autoDNSCompatibility("en", false, rt, false, 0); ok || !strings.Contains(reason, "administrator") {
		t.Errorf("autoDNSCompatibility English = %v, %q; want false with admin hint", ok, reason)
	}
}

func TestStartupForAutoDNSIsEnabledHidden(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "KalyxDNS.exe")
	svc, err := New(Options{DataDir: dir, Logger: log.New(io.Discard, "", 0), ExePath: exe})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})
	startup := &fakeStartup{}
	svc.startup = startup
	svc.isAdmin = true
	target := svc.startupTargetLocked()
	svc.mu.Lock()
	svc.ensureStartupForAutoDNSLocked()
	svc.mu.Unlock()

	if !startup.isEnabled() || startup.lastExe != target {
		t.Errorf("auto-start task = enabled %v exe %q, want %q", startup.isEnabled(), startup.lastExe, target)
	}
	if strings.Join(startup.lastArgs, " ") != "--minimized" {
		t.Errorf("auto-start args = %v, want --minimized", startup.lastArgs)
	}
	if state := svc.State(); !state.Settings.StartWithWindows || !state.Startup.Configured {
		t.Errorf("auto-start not persisted: settings=%+v startup=%+v", state.Settings, state.Startup)
	}
	saved, _, err := config.Load(config.ConfigPath(dir))
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if !saved.Settings.StartWithWindows {
		t.Error("start_with_windows was not saved for automatic DNS persistence")
	}
}

func TestStartupForAutoDNSFailureKeepsPreferenceOff(t *testing.T) {
	dir := t.TempDir()
	svc, err := New(Options{DataDir: dir, Logger: log.New(io.Discard, "", 0), ExePath: filepath.Join(dir, "KalyxDNS.exe")})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})
	startup := &fakeStartup{err: fmt.Errorf("zamanlanmış görev reddedildi")}
	svc.startup = startup
	svc.isAdmin = true
	svc.mu.Lock()
	svc.ensureStartupForAutoDNSLocked()
	svc.mu.Unlock()

	state := svc.State()
	if state.Settings.StartWithWindows || state.Startup.Configured {
		t.Errorf("failed auto-start was persisted: settings=%+v startup=%+v", state.Settings, state.Startup)
	}
	if state.Startup.Error == "" {
		t.Error("failed auto-start produced no visible error")
	}
}

func TestEnsureStartMenuShortcutCreatesUserEntryWhenCommonMissing(t *testing.T) {
	base := t.TempDir()
	exe := filepath.Join(base, "KalyxDNS.exe")
	if err := os.WriteFile(exe, []byte("KalyxDNS test binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{DataDir: base, Logger: log.New(io.Discard, "", 0), ExePath: exe})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})
	svc.installPaths = install.Paths{
		InstallDir:       filepath.Join(base, "Program Files", "KalyxDNS"),
		ExePath:          filepath.Join(base, "Program Files", "KalyxDNS", "KalyxDNS.exe"),
		ShortcutPath:     filepath.Join(base, "common-start-menu", "KalyxDNS.lnk"),
		UserShortcutPath: filepath.Join(base, "user-start-menu", "KalyxDNS.lnk"),
	}
	if err := svc.EnsureStartMenuShortcut(); err != nil {
		t.Fatalf("EnsureStartMenuShortcut() error = %v", err)
	}
	if info, err := os.Stat(svc.installPaths.UserShortcutPath); err != nil || info.IsDir() {
		t.Fatalf("per-user Start Menu shortcut was not created: %v", err)
	}

	// If a common shortcut exists, it is the single entry and no per-user copy
	// may be created alongside it.
	if err := os.Remove(svc.installPaths.UserShortcutPath); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(svc.installPaths.ShortcutPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.installPaths.ShortcutPath, []byte("common shortcut"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureStartMenuShortcut(); err != nil {
		t.Fatalf("EnsureStartMenuShortcut() with common entry error = %v", err)
	}
	if _, err := os.Stat(svc.installPaths.UserShortcutPath); !os.IsNotExist(err) {
		t.Errorf("per-user shortcut was created despite common shortcut: %v", err)
	}
}

func TestDataDirFallbackLogContainsNoRawUserPath(t *testing.T) {
	base := t.TempDir()
	primary := filepath.Join(base, "KalyxDNS")
	if err := os.WriteFile(primary, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{
		DataDir: primary,
		ExePath: filepath.Join(base, "KalyxDNS.exe"),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := svc.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	fallback := primary + "-fallback"
	logData, err := os.ReadFile(config.LogPath(fallback))
	if err != nil {
		t.Fatalf("reading fallback log: %v", err)
	}
	text := string(logData)
	if !strings.Contains(text, "Veri dizini yedek konumu kullanılıyor") {
		t.Errorf("fallback log does not record the fallback decision:\n%s", text)
	}
	if strings.Contains(text, base) || strings.Contains(strings.ToLower(text), `c:\users\`) {
		t.Errorf("fallback log leaked the raw user path:\n%s", text)
	}
	if !strings.Contains(text, "%TEMP%") {
		t.Errorf("fallback log does not contain the masked TEMP label:\n%s", text)
	}
}
