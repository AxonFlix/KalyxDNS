package dnsserver

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

func baseSettings() config.Settings {
	settings := config.DefaultSettings()
	settings.RTTIntervalSec = 3600
	settings.QueryTimeoutMs = 2000
	settings.HedgeMs = 100
	return settings
}

func TestCacheKeyHonorsEDNSPresence(t *testing.T) {
	var calls atomic.Int64
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		calls.Add(1)
		m := newReply(r)
		if len(r.Question) == 1 {
			m.Answer = append(m.Answer, aRR(r.Question[0].Name, "203.0.113.20", 60))
		}
		if r.IsEdns0() != nil {
			m.SetEdns0(1232, false)
		}
		_ = w.WriteMsg(m)
	})
	upstreamAddr, _ := startTestUpstream(t, handler)
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams: []config.ServerConfig{{
			ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upstreamAddr, Enabled: true,
		}},
		Settings: baseSettings(),
		Cache: cache.Options{
			MaxEntries: 100, MinTTL: 5 * time.Second, MaxTTL: time.Hour, ServeStale: true, StaleTTL: time.Minute,
		},
	})
	send := func(edns bool) *dns.Msg {
		t.Helper()
		req := new(dns.Msg)
		req.SetQuestion("edns.test.", dns.TypeA)
		req.RecursionDesired = true
		req.Id = 0x5151
		if edns {
			req.SetEdns0(1232, false)
		}
		client := &dns.Client{Net: "udp", Timeout: 5 * time.Second}
		resp, _, err := client.Exchange(req, env.addr)
		if err != nil {
			t.Fatalf("exchange (edns=%v): %v", edns, err)
		}
		return resp
	}
	if resp := send(true); resp.IsEdns0() == nil {
		t.Fatal("EDNS response lost its OPT record")
	}
	if resp := send(false); resp.IsEdns0() != nil {
		t.Error("non-EDNS query received an OPT record")
	}
	if calls.Load() != 2 {
		t.Errorf("upstream calls = %d, want 2: EDNS and non-EDNS must not share a cache entry", calls.Load())
	}
}

func TestCacheHitEchoesCurrentQuestionCase(t *testing.T) {
	var calls atomic.Int64
	upstreamAddr, _ := startTestUpstream(t, recordHandler("203.0.113.21", "", 60, &calls))
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams: []config.ServerConfig{{
			ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upstreamAddr, Enabled: true,
		}},
		Settings: baseSettings(),
		Cache: cache.Options{
			MaxEntries: 100, MinTTL: 5 * time.Second, MaxTTL: time.Hour, ServeStale: true, StaleTTL: time.Minute,
		},
	})
	first := env.queryUDP(t, "MiXeD.Example", dns.TypeA)
	if first.Question[0].Name != "MiXeD.Example." {
		t.Fatalf("first question name = %q", first.Question[0].Name)
	}
	second := env.queryUDP(t, "mixed.example", dns.TypeA)
	if second.Question[0].Name != "mixed.example." {
		t.Errorf("cached question name = %q, want current request case", second.Question[0].Name)
	}
	if calls.Load() != 1 {
		t.Errorf("upstream calls = %d, want 1 (case-insensitive cache hit)", calls.Load())
	}
}

func TestQueryCacheAndTCP(t *testing.T) {
	var upstreamCalls atomic.Int64
	upstreamAddr, _ := startTestUpstream(t, recordHandler("203.0.113.10", "", 60, &upstreamCalls))
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams: []config.ServerConfig{{
			ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upstreamAddr, Enabled: true,
		}},
		Settings: baseSettings(),
		Cache: cache.Options{
			MaxEntries: 100, MinTTL: 5 * time.Second, MaxTTL: time.Hour, ServeStale: true, StaleTTL: time.Minute,
		},
	})

	first := env.queryUDP(t, "example.test", dns.TypeA)
	if first.Id != 0x4242 {
		t.Errorf("response ID = %#x, want 0x4242", first.Id)
	}
	if first.Rcode != dns.RcodeSuccess || len(first.Answer) != 1 {
		t.Fatalf("first response rcode=%s answers=%+v", dns.RcodeToString[first.Rcode], first.Answer)
	}
	if got := first.Answer[0].(*dns.A).A.String(); got != "203.0.113.10" {
		t.Errorf("first answer = %s, want 203.0.113.10", got)
	}
	if !first.RecursionAvailable {
		t.Error("response RA flag is not set")
	}
	if ttl := first.Answer[0].Header().Ttl; ttl != 60 {
		t.Errorf("answer TTL = %d, want 60", ttl)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("upstream calls after first query = %d, want 1", upstreamCalls.Load())
	}

	second := env.queryTCP(t, "example.test", dns.TypeA)
	if second.Rcode != dns.RcodeSuccess || len(second.Answer) != 1 || second.Answer[0].(*dns.A).A.String() != "203.0.113.10" {
		t.Errorf("TCP cache response = rcode %s answers %+v", dns.RcodeToString[second.Rcode], second.Answer)
	}
	if upstreamCalls.Load() != 1 {
		t.Errorf("second query went upstream; calls = %d, want 1", upstreamCalls.Load())
	}

	logs := env.logs.Since(0)
	if len(logs) != 2 {
		t.Fatalf("logs = %d, want 2: %+v", len(logs), logs)
	}
	if logs[0].Cache != "MISS" || logs[0].Server != "Local UDP" || logs[0].Domain != "example.test" || logs[0].QType != "A" || logs[0].RCode != "NOERROR" {
		t.Errorf("first log = %+v", logs[0])
	}
	if logs[1].Cache != "HIT" || logs[1].Server != "Local UDP" || logs[1].RCode != "NOERROR" {
		t.Errorf("second log = %+v", logs[1])
	}
	m := env.server.Metrics()
	if m.Queries != 2 || m.Completed != 2 || m.Errors != 0 || m.Dropped != 0 || m.CacheHits != 1 || m.CacheMisses != 1 || m.StaleHits != 0 {
		t.Errorf("metrics = %+v", m)
	}
	stats := env.cache.Snapshot()
	if stats.Entries != 1 || stats.Hits != 1 || stats.Misses != 1 {
		t.Errorf("cache stats = %+v", stats)
	}

	// Stopping the server closes both listeners.
	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := env.server.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	checkClient := &dns.Client{Net: "udp", Timeout: 300 * time.Millisecond}
	req := new(dns.Msg)
	req.SetQuestion("after-stop.test.", dns.TypeA)
	if _, _, err := checkClient.Exchange(req, env.addr); err == nil {
		t.Error("query succeeded after Stop()")
	}
}

func TestRulesBlockEmptyAndServerTarget(t *testing.T) {
	var callsA, callsB atomic.Int64
	upA, _ := startTestUpstream(t, recordHandler("198.51.100.1", "", 60, &callsA))
	upB, _ := startTestUpstream(t, recordHandler("198.51.100.2", "", 60, &callsB))
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams: []config.ServerConfig{
			{ID: "a", Name: "Upstream A", Protocol: config.ProtocolUDP, Address: upA, Enabled: true},
			{ID: "b", Name: "Upstream B", Protocol: config.ProtocolUDP, Address: upB, Enabled: true},
		},
		Rules: []config.Rule{
			{ID: "r1", Pattern: "blocked.test", Action: config.RuleBlock, BlockMode: config.BlockNXDOMAIN, Priority: 1, Enabled: true},
			{ID: "r2", Pattern: "empty.test", Action: config.RuleBlock, BlockMode: config.BlockEmpty, Priority: 2, Enabled: true},
			{ID: "r3", Pattern: "specific.test", Action: config.RuleServer, ServerID: "b", Priority: 3, Enabled: true},
			{ID: "r4", Pattern: "*.example.test", Action: config.RuleAuto, Priority: 4, Enabled: true},
		},
		Settings: baseSettings(),
	})

	blocked := env.queryUDP(t, "blocked.test", dns.TypeA)
	if blocked.Rcode != dns.RcodeNameError || len(blocked.Answer) != 0 || !blocked.RecursionAvailable {
		t.Errorf("blocked response = rcode %s answers %d RA %v", dns.RcodeToString[blocked.Rcode], len(blocked.Answer), blocked.RecursionAvailable)
	}
	empty := env.queryUDP(t, "empty.test", dns.TypeA)
	if empty.Rcode != dns.RcodeSuccess || len(empty.Answer) != 0 {
		t.Errorf("empty-block response = rcode %s answers %d", dns.RcodeToString[empty.Rcode], len(empty.Answer))
	}
	if callsA.Load() != 0 || callsB.Load() != 0 {
		t.Fatalf("blocked queries reached upstream: a=%d b=%d", callsA.Load(), callsB.Load())
	}

	specific := env.queryUDP(t, "specific.test", dns.TypeA)
	if specific.Rcode != dns.RcodeSuccess || len(specific.Answer) != 1 || specific.Answer[0].(*dns.A).A.String() != "198.51.100.2" {
		t.Errorf("specific response = %+v", specific.Answer)
	}
	if callsA.Load() != 0 || callsB.Load() != 1 {
		t.Errorf("specific rule calls = a:%d b:%d, want 0/1", callsA.Load(), callsB.Load())
	}

	auto := env.queryUDP(t, "api.example.test", dns.TypeA)
	if auto.Rcode != dns.RcodeSuccess || len(auto.Answer) != 1 || auto.Answer[0].(*dns.A).A.String() != "198.51.100.1" {
		t.Errorf("auto response = %+v", auto.Answer)
	}
	if callsA.Load() != 1 || callsB.Load() != 1 {
		t.Errorf("auto query calls = a:%d b:%d, want 1/1", callsA.Load(), callsB.Load())
	}

	logs := env.logs.Since(0)
	if len(logs) != 4 {
		t.Fatalf("logs = %d, want 4: %+v", len(logs), logs)
	}
	if logs[0].Cache != "BLOCK" || logs[0].Server != "Kural: Block" || logs[0].RCode != "NXDOMAIN" || logs[0].Rule != "blocked.test" {
		t.Errorf("blocked log = %+v", logs[0])
	}
	if logs[1].Cache != "BLOCK" || logs[1].RCode != "NOERROR" || logs[1].Rule != "empty.test" {
		t.Errorf("empty-block log = %+v", logs[1])
	}
	if logs[2].Cache != "MISS" || logs[2].Server != "Upstream B" || logs[2].Rule != "specific.test" || logs[2].Domain != "specific.test" {
		t.Errorf("specific log = %+v", logs[2])
	}
	if logs[3].Cache != "MISS" || logs[3].Server != "Upstream A" || logs[3].Rule != "*.example.test" {
		t.Errorf("auto log = %+v", logs[3])
	}
	m := env.server.Metrics()
	if m.Queries != 4 || m.Blocked != 2 || m.CacheMisses != 2 || m.CacheHits != 0 || m.Errors != 0 {
		t.Errorf("metrics = %+v", m)
	}
}

func TestAAAAFilterAndANYStripping(t *testing.T) {
	var calls atomic.Int64
	upAddr, _ := startTestUpstream(t, recordHandler("203.0.113.10", "2001:db8::10", 60, &calls))
	settings := baseSettings()
	settings.FilterAAAA = true
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams: []config.ServerConfig{{ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upAddr, Enabled: true}},
		Settings:  settings,
	})

	filtered := env.queryUDP(t, "example.test", dns.TypeAAAA)
	if filtered.Rcode != dns.RcodeSuccess || len(filtered.Answer) != 0 {
		t.Errorf("filtered AAAA response = rcode %s answers %+v", dns.RcodeToString[filtered.Rcode], filtered.Answer)
	}
	if calls.Load() != 0 {
		t.Fatalf("filtered AAAA query reached upstream")
	}
	logs := env.logs.Since(0)
	if len(logs) != 1 || logs[0].Cache != "FILTER" || logs[0].Server != "AAAA filtresi" || logs[0].QType != "AAAA" {
		t.Errorf("filter log = %+v", logs)
	}

	aResp := env.queryUDP(t, "example.test", dns.TypeA)
	if aResp.Rcode != dns.RcodeSuccess || len(aResp.Answer) != 1 || aResp.Answer[0].(*dns.A).A.String() != "203.0.113.10" {
		t.Errorf("A response while filtering = %+v", aResp.Answer)
	}

	// Turn the filter off: AAAA answers flow again (different cache key).
	settings.FilterAAAA = false
	env.setSettings(settings)
	aaaa := env.queryUDP(t, "example.test", dns.TypeAAAA)
	if aaaa.Rcode != dns.RcodeSuccess || len(aaaa.Answer) != 1 || aaaa.Answer[0].(*dns.AAAA).AAAA.String() != "2001:db8::10" {
		t.Errorf("unfiltered AAAA response = rcode %s answers %+v", dns.RcodeToString[aaaa.Rcode], aaaa.Answer)
	}
	if calls.Load() != 2 {
		t.Errorf("unfiltered AAAA calls = %d, want 2 (A + AAAA)", calls.Load())
	}

	// Turn the filter on for ANY: only the A record must be returned and the
	// filtered response must be cached safely under the f1 key.
	settings.FilterAAAA = true
	env.setSettings(settings)
	anyResp := env.queryUDP(t, "any.test", dns.TypeANY)
	if anyResp.Rcode != dns.RcodeSuccess || len(anyResp.Answer) != 1 {
		t.Fatalf("filtered ANY answers = %+v, want only A", anyResp.Answer)
	}
	if _, ok := anyResp.Answer[0].(*dns.A); !ok {
		t.Errorf("filtered ANY answer type = %T, want *dns.A", anyResp.Answer[0])
	}
	if calls.Load() != 3 {
		t.Errorf("ANY upstream calls = %d, want 3", calls.Load())
	}
	anyAgain := env.queryUDP(t, "any.test", dns.TypeANY)
	if len(anyAgain.Answer) != 1 {
		t.Errorf("cached ANY answers = %+v, want only A", anyAgain.Answer)
	}
	if calls.Load() != 3 {
		t.Errorf("cached ANY went upstream: calls = %d", calls.Load())
	}
	logs = env.logs.Since(0)
	last := logs[len(logs)-1]
	if last.Cache != "HIT" || last.QType != "ANY" {
		t.Errorf("last ANY log = %+v, want HIT", last)
	}
	foundFilterLog := false
	for _, entry := range logs {
		if entry.QType == "ANY" && entry.Cache == "MISS" {
			foundFilterLog = true
		}
	}
	if !foundFilterLog {
		t.Errorf("missing ANY MISS log")
	}
	m := env.server.Metrics()
	if m.Filtered < 2 {
		t.Errorf("filtered metric = %d, want at least 2", m.Filtered)
	}
}

func TestServeStaleServesImmediatelyAndRefreshes(t *testing.T) {
	var calls atomic.Int64
	refreshStarted := make(chan struct{})
	releaseRefresh := make(chan struct{})
	refreshFinished := make(chan struct{})
	var startedOnce, finishedOnce, releaseOnce sync.Once
	safeRelease := func() { releaseOnce.Do(func() { close(releaseRefresh) }) }
	t.Cleanup(safeRelease)

	handler := func(w dns.ResponseWriter, r *dns.Msg) {
		n := calls.Add(1)
		m := newReply(r)
		if n == 1 {
			m.Answer = append(m.Answer, aRR(r.Question[0].Name, "203.0.113.1", 1))
			_ = w.WriteMsg(m)
			return
		}
		startedOnce.Do(func() { close(refreshStarted) })
		<-releaseRefresh
		m.Answer = append(m.Answer, aRR(r.Question[0].Name, "203.0.113.2", 60))
		_ = w.WriteMsg(m)
		finishedOnce.Do(func() { close(refreshFinished) })
	}
	upAddr, _ := startTestUpstream(t, dns.HandlerFunc(handler))
	settings := baseSettings()
	settings.QueryTimeoutMs = 3000
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams: []config.ServerConfig{{ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upAddr, Enabled: true}},
		Settings:  settings,
		Cache: cache.Options{
			MaxEntries: 100, MinTTL: 0, MaxTTL: time.Minute, ServeStale: true, StaleTTL: 10 * time.Minute,
		},
	})

	first := env.queryUDP(t, "stale.test", dns.TypeA)
	if len(first.Answer) != 1 || first.Answer[0].(*dns.A).A.String() != "203.0.113.1" {
		t.Fatalf("first answer = %+v", first.Answer)
	}
	if calls.Load() != 1 {
		t.Fatalf("initial upstream calls = %d, want 1", calls.Load())
	}
	time.Sleep(1200 * time.Millisecond) // let the 1-second answer expire

	start := time.Now()
	stale := env.queryUDP(t, "stale.test", dns.TypeA)
	elapsed := time.Since(start)
	if len(stale.Answer) != 1 || stale.Answer[0].(*dns.A).A.String() != "203.0.113.1" {
		t.Fatalf("stale answer = %+v", stale.Answer)
	}
	if elapsed > 120*time.Millisecond {
		t.Errorf("serve-stale response took %v, want immediate answer", elapsed)
	}
	logs := env.logs.Since(0)
	if len(logs) < 2 || logs[1].Cache != "STALE" || logs[1].Server != "Local UDP" {
		t.Errorf("stale log = %+v", logs)
	}
	if m := env.server.Metrics(); m.StaleHits != 1 {
		t.Errorf("stale hits = %d, want 1", m.StaleHits)
	}

	// The background refresh is asynchronous: it must reach the upstream
	// shortly after the stale answer was served.
	select {
	case <-refreshStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("background refresh never reached the upstream")
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("upstream calls with refresh in flight = %d, want 2", got)
	}
	safeRelease()
	select {
	case <-refreshFinished:
	case <-time.After(2 * time.Second):
		t.Fatal("background refresh did not finish")
	}

	// The refreshed answer replaces the stale entry.
	deadline := time.Now().Add(2 * time.Second)
	var fresh *dns.Msg
	for time.Now().Before(deadline) {
		fresh = env.queryUDP(t, "stale.test", dns.TypeA)
		if len(fresh.Answer) == 1 && fresh.Answer[0].(*dns.A).A.String() == "203.0.113.2" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(fresh.Answer) != 1 || fresh.Answer[0].(*dns.A).A.String() != "203.0.113.2" {
		t.Fatalf("refreshed answer = %+v, want 203.0.113.2", fresh.Answer)
	}
	if calls.Load() != 2 {
		t.Errorf("upstream calls = %d, want exactly 2", calls.Load())
	}
	logs = env.logs.Since(0)
	if last := logs[len(logs)-1]; last.Cache != "HIT" || last.RCode != "NOERROR" {
		t.Errorf("last log after refresh = %+v, want HIT", last)
	}
}

func TestPrivilegedPrimaryRequiresElevation(t *testing.T) {
	fallbackPort := freePort(t)
	fallbackAddr := fmt.Sprintf("127.0.0.1:%d", fallbackPort)
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams:        []config.ServerConfig{{ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: "127.0.0.1:9", Enabled: true}},
		Settings:         baseSettings(),
		Logger:           logger,
		PrimaryAddr:      "127.0.0.1:53",
		FallbackAddr:     fallbackAddr,
		EnforceElevation: true,
		Elevated:         false,
	})
	rt := env.server.Runtime()
	if !rt.FallbackUsed {
		t.Fatalf("Runtime().FallbackUsed = false, want true for unelevated privileged port")
	}
	if rt.EffectiveAddr != fallbackAddr {
		t.Errorf("effective addr = %s, want fallback %s", rt.EffectiveAddr, fallbackAddr)
	}
	if rt.FallbackReason == "" {
		t.Error("FallbackReason is empty for an unelevated privileged port")
	}
	if !strings.Contains(logBuf.String(), "yönetici izni olmadan") {
		t.Errorf("log does not explain the elevation fallback: %s", logBuf.String())
	}
}

func TestTemporaryLoopbackFallbackWhenConfiguredFallbackIsUnavailable(t *testing.T) {
	occupied, _ := occupyPort(t)
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams:        []config.ServerConfig{{ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: "127.0.0.1:9", Enabled: true}},
		Settings:         baseSettings(),
		Logger:           logger,
		PrimaryAddr:      "127.0.0.1:53",
		FallbackAddr:     occupied,
		EnforceElevation: true,
		Elevated:         false,
	})
	rt := env.server.Runtime()
	if !rt.FallbackUsed {
		t.Fatalf("Runtime().FallbackUsed = false, want true")
	}
	if rt.EffectiveAddr == "127.0.0.1:53" || rt.EffectiveAddr == occupied {
		t.Errorf("effective addr = %s, want a temporary loopback port", rt.EffectiveAddr)
	}
	if rt.EffectivePort <= 0 {
		t.Errorf("effective port = %d, want a bound port", rt.EffectivePort)
	}
	if !strings.Contains(rt.FallbackReason, "geçici") {
		t.Errorf("fallback reason = %q, want a temporary-port explanation", rt.FallbackReason)
	}
	if !strings.Contains(logBuf.String(), "Geçici yedek dinleme adresi etkin") {
		t.Errorf("log does not mention the temporary listener: %s", logBuf.String())
	}
}

func TestFallbackPortWhenPrimaryIsBusy(t *testing.T) {
	primaryAddr, _ := occupyPort(t)
	fallbackPort := freePort(t)
	for fmt.Sprintf("127.0.0.1:%d", fallbackPort) == primaryAddr {
		fallbackPort = freePort(t)
	}
	fallbackAddr := fmt.Sprintf("127.0.0.1:%d", fallbackPort)
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)
	upAddr, _ := startTestUpstream(t, recordHandler("203.0.113.10", "", 60, nil))
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams:    []config.ServerConfig{{ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upAddr, Enabled: true}},
		Settings:     baseSettings(),
		Logger:       logger,
		PrimaryAddr:  primaryAddr,
		FallbackAddr: fallbackAddr,
		PortOwner: func(port int, network string) string {
			return fmt.Sprintf("PID 4242 (dummy-%s)", network)
		},
	})
	rt := env.server.Runtime()
	if !rt.FallbackUsed {
		t.Fatalf("Runtime().FallbackUsed = false, want true")
	}
	if rt.EffectiveAddr != fallbackAddr || env.addr != fallbackAddr {
		t.Errorf("effective addr = %s / %s, want fallback %s", rt.EffectiveAddr, env.addr, fallbackAddr)
	}
	if rt.EffectivePort != fallbackPort {
		t.Errorf("effective port = %d, want %d", rt.EffectivePort, fallbackPort)
	}
	if want := "UDP: PID 4242 (dummy-udp), TCP: PID 4242 (dummy-tcp)"; rt.FallbackOwner != want {
		t.Errorf("fallback owner = %q, want %q", rt.FallbackOwner, want)
	}
	if !strings.Contains(rt.FallbackReason, "PID 4242") || !strings.Contains(rt.FallbackReason, "kullanılamıyor") {
		t.Errorf("fallback reason = %q, want primary-conflict owner explanation", rt.FallbackReason)
	}
	if len(rt.Endpoints) != 2 {
		t.Errorf("endpoints = %+v, want UDP+TCP on fallback", rt.Endpoints)
	}
	resp := env.queryUDP(t, "fallback.test", dns.TypeA)
	if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 {
		t.Errorf("fallback query response = %+v", resp)
	}
	logText := logBuf.String()
	for _, want := range []string{"kullanılamıyor", "PID 4242 (dummy-udp)", "Yedek dinleme adresine geçildi", "YEDEK PORT"} {
		if !strings.Contains(logText, want) {
			t.Errorf("log missing %q:\n%s", want, logText)
		}
	}
}

func TestNoUpstreamReturnsServfail(t *testing.T) {
	env := newTestDNSServer(t, testDNSSetup{Settings: baseSettings()})
	resp := env.queryUDP(t, "no-upstream.test", dns.TypeA)
	if resp.Rcode != dns.RcodeServerFailure || !resp.RecursionAvailable {
		t.Errorf("response = rcode %s RA=%v, want SERVFAIL", dns.RcodeToString[resp.Rcode], resp.RecursionAvailable)
	}
	logs := env.logs.Since(0)
	if len(logs) != 1 || logs[0].Cache != "ERROR" || logs[0].RCode != "SERVFAIL" || logs[0].Server != "—" || logs[0].Detail == "" {
		t.Errorf("error log = %+v", logs)
	}
	m := env.server.Metrics()
	if m.Queries != 1 || m.Completed != 1 || m.Errors != 1 {
		t.Errorf("metrics = %+v", m)
	}
}

func TestConcurrentCacheAndUpstreamQueries(t *testing.T) {
	var upstreamCalls atomic.Int64
	upAddr, _ := startTestUpstream(t, recordHandler("203.0.113.10", "", 120, &upstreamCalls))
	env := newTestDNSServer(t, testDNSSetup{
		Upstreams:  []config.ServerConfig{{ID: "local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: upAddr, Enabled: true}},
		Settings:   baseSettings(),
		MaxWorkers: 128,
	})
	first := env.queryUDP(t, "shared.test", dns.TypeA)
	if len(first.Answer) != 1 {
		t.Fatalf("initial query failed: %+v", first.Answer)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("initial upstream calls = %d", upstreamCalls.Load())
	}

	const cachedQueries = 48
	var wg sync.WaitGroup
	errs := make(chan error, cachedQueries+32)
	for i := 0; i < cachedQueries; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := env.exchange("udp", "shared.test", dns.TypeA)
			if err != nil {
				errs <- err
				return
			}
			if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 {
				errs <- fmt.Errorf("bad cached response: rcode=%d answers=%d", resp.Rcode, len(resp.Answer))
			}
		}()
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent cached queries failed: %v", <-errs)
	}
	if upstreamCalls.Load() != 1 {
		t.Errorf("cached queries reached upstream: calls = %d, want 1", upstreamCalls.Load())
	}

	const uniqueQueries = 24
	for i := 0; i < uniqueQueries; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := env.exchange("udp", fmt.Sprintf("unique-%d.test", i), dns.TypeA)
			if err != nil {
				errs <- err
				return
			}
			if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 {
				errs <- fmt.Errorf("bad unique response %d: %+v", i, resp)
			}
		}(i)
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent upstream queries failed: %v", <-errs)
	}
	if upstreamCalls.Load() != 1+uniqueQueries {
		t.Errorf("upstream calls = %d, want %d", upstreamCalls.Load(), 1+uniqueQueries)
	}
	m := env.server.Metrics()
	wantQueries := uint64(1 + cachedQueries + uniqueQueries)
	if m.Queries != wantQueries || m.Completed != wantQueries || m.Errors != 0 || m.Dropped != 0 {
		t.Errorf("metrics = %+v, want queries/completed=%d", m, wantQueries)
	}
	if m.CacheHits != cachedQueries || m.CacheMisses != 1+uniqueQueries {
		t.Errorf("cache metrics = %+v, want hits=%d misses=%d", m, cachedQueries, 1+uniqueQueries)
	}
	if logs := env.logs.Len(); logs != int(wantQueries) {
		t.Errorf("log count = %d, want %d", logs, wantQueries)
	}
}
