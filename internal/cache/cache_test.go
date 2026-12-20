package cache

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newTestCache(t *testing.T, opts Options) (*Cache, *fakeClock) {
	t.Helper()
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0).UTC()}
	opts.Now = clock.Now
	return New(opts), clock
}

func testQuestion(name string, qtype uint16) dns.Question {
	return dns.Question{Name: dns.Fqdn(name), Qtype: qtype, Qclass: dns.ClassINET}
}

func aResponse(name, ip string, ttl uint32) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	m.Response = true
	m.RecursionAvailable = true
	m.Answer = []dns.RR{&dns.A{
		Hdr: dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ttl},
		A:   net.ParseIP(ip).To4(),
	}}
	return m
}

func nxdomainResponse(name string, ttl, minimum uint32) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	m.Response = true
	m.Rcode = dns.RcodeNameError
	m.Ns = []dns.RR{&dns.SOA{
		Hdr:     dns.RR_Header{Name: "test.", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: ttl},
		Ns:      "ns.test.",
		Mbox:    "hostmaster.test.",
		Serial:  1,
		Refresh: 3600,
		Retry:   600,
		Expire:  86400,
		Minttl:  minimum,
	}}
	return m
}

func nodataResponse(name string, ttl, minimum uint32) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeAAAA)
	m.Response = true
	m.Rcode = dns.RcodeSuccess
	m.Ns = []dns.RR{&dns.SOA{
		Hdr:     dns.RR_Header{Name: "test.", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: ttl},
		Ns:      "ns.test.",
		Mbox:    "hostmaster.test.",
		Serial:  1,
		Refresh: 3600,
		Retry:   600,
		Expire:  86400,
		Minttl:  minimum,
	}}
	return m
}

func cnameNodataResponse(name string, cnameTTL, soaTTL, minimum uint32) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	m.Response = true
	m.Rcode = dns.RcodeSuccess
	m.Answer = []dns.RR{&dns.CNAME{
		Hdr:    dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: cnameTTL},
		Target: dns.Fqdn("target.test"),
	}}
	m.Ns = []dns.RR{&dns.SOA{
		Hdr:     dns.RR_Header{Name: "test.", Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: soaTTL},
		Ns:      "ns.test.",
		Mbox:    "hostmaster.test.",
		Serial:  1,
		Refresh: 3600,
		Retry:   600,
		Expire:  86400,
		Minttl:  minimum,
	}}
	return m
}

func defaultTestOptions() Options {
	return Options{
		MaxEntries: 100,
		MinTTL:     10 * time.Second,
		MaxTTL:     120 * time.Second,
		ServeStale: true,
		StaleTTL:   10 * time.Minute,
	}
}

func TestFreshHitDecrementsTTLAndClamps(t *testing.T) {
	c, clock := newTestCache(t, defaultTestOptions())
	key := Key(testQuestion("example.test", dns.TypeA), false, "auto")
	msg := aResponse("example.test", "203.0.113.10", 60)
	msg.Id = 4242
	if !c.Set(key, msg, "Cloudflare", c.Generation()) {
		t.Fatal("Set() returned false")
	}
	if msg.Id != 4242 || msg.Answer[0].Header().Ttl != 60 {
		t.Errorf("Set mutated caller message: id=%d ttl=%d", msg.Id, msg.Answer[0].Header().Ttl)
	}
	clock.Advance(5 * time.Second)
	lookup := c.Get(key)
	if lookup.State != Fresh {
		t.Fatalf("state = %v, want Fresh", lookup.State)
	}
	if lookup.Server != "Cloudflare" {
		t.Errorf("server = %q", lookup.Server)
	}
	if lookup.Msg.Id != 0 {
		t.Errorf("cached response ID = %d, want 0", lookup.Msg.Id)
	}
	if ttl := lookup.Msg.Answer[0].Header().Ttl; ttl != 55 {
		t.Errorf("TTL after 5s = %d, want 55", ttl)
	}
	// Minimum clamp: a 1 second record is kept for MinTTL (10 seconds).
	if !c.Set("min", aResponse("min.test", "203.0.113.1", 1), "s", c.Generation()) {
		t.Fatal("Set(min) failed")
	}
	clock.Advance(9 * time.Second)
	if got := c.Get("min"); got.State != Fresh || got.Msg.Answer[0].Header().Ttl != 1 {
		t.Errorf("min clamp hit = state %v ttl %v", got.State, got.Msg)
	}
	// Maximum clamp: a 3600 second record is capped at MaxTTL (120 seconds).
	clock.Advance(1 * time.Second) // min entry is now expired; original set is at age 15s
	if !c.Set("max", aResponse("max.test", "203.0.113.2", 3600), "s", c.Generation()) {
		t.Fatal("Set(max) failed")
	}
	clock.Advance(119 * time.Second)
	got := c.Get("max")
	if got.State != Fresh || got.Msg.Answer[0].Header().Ttl != 1 {
		t.Fatalf("max clamp hit = state %v ttl %v", got.State, got.Msg)
	}
	clock.Advance(1 * time.Second)
	if got := c.Get("max"); got.State != Stale {
		t.Errorf("max entry after TTL = %v, want Stale", got.State)
	}
}

func TestStaleServeRefreshAndGeneration(t *testing.T) {
	opts := defaultTestOptions()
	opts.MinTTL = 0
	c, clock := newTestCache(t, opts)
	key := Key(testQuestion("stale.test", dns.TypeA), false, "auto")
	if !c.Set(key, aResponse("stale.test", "203.0.113.5", 5), "Srv", c.Generation()) {
		t.Fatal("Set failed")
	}
	clock.Advance(6 * time.Second)
	stale := c.Get(key)
	if stale.State != Stale {
		t.Fatalf("state = %v, want Stale", stale.State)
	}
	if stale.Msg.Answer[0].Header().Ttl != StaleAnswerTTL {
		t.Errorf("stale TTL = %d, want %d", stale.Msg.Answer[0].Header().Ttl, StaleAnswerTTL)
	}
	gen, ok := c.BeginRefresh(key)
	if !ok {
		t.Fatal("BeginRefresh() = false, want true")
	}
	if _, second := c.BeginRefresh(key); second {
		t.Error("second concurrent BeginRefresh succeeded")
	}
	stats := c.Snapshot()
	if stats.StaleHits != 1 || stats.Refreshes != 1 {
		t.Errorf("stats after stale begin = %+v", stats)
	}
	// A background refresh succeeds and replaces the entry.
	if !c.Set(key, aResponse("stale.test", "203.0.113.6", 80), "Srv", gen) {
		t.Fatal("refresh Set failed")
	}
	fresh := c.Get(key)
	if fresh.State != Fresh || fresh.Msg.Answer[0].(*dns.A).A.String() != "203.0.113.6" {
		t.Fatalf("refreshed entry = %+v", fresh)
	}
	if _, ok := c.BeginRefresh(key); ok {
		t.Error("BeginRefresh succeeded on a fresh entry")
	}

	// A refresh from before a flush must not repopulate the cache.
	clock.Advance(100 * time.Second)
	if got := c.Get(key); got.State != Stale {
		t.Fatalf("expected stale before flush, got %v", got.State)
	}
	oldGen, ok := c.BeginRefresh(key)
	if !ok {
		t.Fatal("BeginRefresh before flush failed")
	}
	c.Flush()
	if c.Len() != 0 {
		t.Errorf("Len after Flush = %d", c.Len())
	}
	if c.Set(key, aResponse("stale.test", "203.0.113.7", 80), "Srv", oldGen) {
		t.Error("late refresh Set with stale generation succeeded")
	}
	if c.Len() != 0 {
		t.Error("late refresh repopulated flushed cache")
	}
	c.EndRefresh(key, oldGen)
	newGen := c.Generation()
	if newGen == oldGen {
		t.Error("Flush did not increment generation")
	}
	if !c.Set(key, aResponse("stale.test", "203.0.113.8", 80), "Srv", newGen) {
		t.Error("Set with current generation failed after flush")
	}
	if got := c.Get(key); got.State != Fresh || got.Msg.Answer[0].(*dns.A).A.String() != "203.0.113.8" {
		t.Errorf("new entry after flush = %+v", got)
	}
}

func TestServeStaleDisabled(t *testing.T) {
	opts := defaultTestOptions()
	opts.ServeStale = false
	opts.MinTTL = 0
	c, clock := newTestCache(t, opts)
	key := "no-stale"
	if !c.Set(key, aResponse("x.test", "203.0.113.1", 5), "s", c.Generation()) {
		t.Fatal("Set failed")
	}
	clock.Advance(6 * time.Second)
	if got := c.Get(key); got.State != Miss {
		t.Fatalf("state = %v, want Miss", got.State)
	}
	if c.Len() != 0 {
		t.Errorf("expired entry was not removed: len=%d", c.Len())
	}
	if _, ok := c.BeginRefresh(key); ok {
		t.Error("BeginRefresh succeeded with serve-stale disabled")
	}
	stats := c.Snapshot()
	if stats.Misses != 1 || stats.StaleHits != 0 {
		t.Errorf("stats = %+v", stats)
	}
}

func TestNegativeCaching(t *testing.T) {
	c, clock := newTestCache(t, defaultTestOptions())
	nxKey := Key(testQuestion("missing.test", dns.TypeA), false, "auto")
	if !c.Set(nxKey, nxdomainResponse("missing.test", 300, 60), "Srv", c.Generation()) {
		t.Fatal("NXDOMAIN Set failed")
	}
	stats := c.Snapshot()
	if stats.NegativeSets != 1 || stats.Entries != 1 {
		t.Errorf("negative stats = %+v", stats)
	}
	clock.Advance(30 * time.Second)
	lookup := c.Get(nxKey)
	if lookup.State != Fresh || lookup.Msg.Rcode != dns.RcodeNameError {
		t.Fatalf("negative lookup = state %v rcode %v", lookup.State, lookup.Msg)
	}
	soa := lookup.Msg.Ns[0].(*dns.SOA)
	if soa.Hdr.Ttl != 30 {
		t.Errorf("negative SOA TTL after 30s = %d, want 30", soa.Hdr.Ttl)
	}
	clock.Advance(30 * time.Second)
	if got := c.Get(nxKey); got.State != Stale {
		t.Errorf("negative entry after negative TTL = %v, want Stale", got.State)
	}

	nodataKey := Key(testQuestion("empty.test", dns.TypeAAAA), false, "auto")
	if !c.Set(nodataKey, nodataResponse("empty.test", 40, 40), "Srv", c.Generation()) {
		t.Fatal("NODATA Set failed")
	}
	if got := c.Get(nodataKey); got.State != Fresh || got.Msg.Rcode != dns.RcodeSuccess || len(got.Msg.Answer) != 0 {
		t.Errorf("NODATA lookup = %+v", got)
	}

	noSOA := new(dns.Msg)
	noSOA.SetQuestion("nosoa.test.", dns.TypeA)
	noSOA.Response = true
	noSOA.Rcode = dns.RcodeNameError
	if c.Set("nosoa", noSOA, "Srv", c.Generation()) {
		t.Error("NXDOMAIN without SOA was cached")
	}
	bodyless := new(dns.Msg)
	bodyless.SetQuestion("empty2.test.", dns.TypeA)
	bodyless.Response = true
	if c.Set("nodata-no-soa", bodyless, "Srv", c.Generation()) {
		t.Error("NODATA without SOA was cached")
	}
}

func TestZeroTTLBehaviour(t *testing.T) {
	// With MinTTL=0 a zero-TTL positive answer is not cached.
	opts := defaultTestOptions()
	opts.MinTTL = 0
	c, _ := newTestCache(t, opts)
	if c.Set("zero", aResponse("zero.test", "203.0.113.1", 0), "s", c.Generation()) {
		t.Error("zero TTL answer cached with MinTTL=0")
	}
	// With the default MinTTL the same answer is clamped and cached.
	c2, _ := newTestCache(t, defaultTestOptions())
	if !c2.Set("zero", aResponse("zero.test", "203.0.113.1", 0), "s", c2.Generation()) {
		t.Error("zero TTL answer was not clamped to MinTTL")
	}
	got := c2.Get("zero")
	if got.State != Fresh || got.Msg.Answer[0].Header().Ttl != 10 {
		t.Errorf("clamped zero TTL = %+v", got)
	}
}

func TestRejectsUncacheable(t *testing.T) {
	c, _ := newTestCache(t, defaultTestOptions())
	gen := c.Generation()
	cases := []struct {
		name string
		msg  *dns.Msg
	}{
		{"nil", nil},
		{"query not response", new(dns.Msg).SetQuestion("q.test.", dns.TypeA)},
	}
	truncated := aResponse("trunc.test", "203.0.113.1", 60)
	truncated.Truncated = true
	cases = append(cases, struct {
		name string
		msg  *dns.Msg
	}{"truncated", truncated})
	for _, rcode := range []int{dns.RcodeServerFailure, dns.RcodeRefused, dns.RcodeFormatError} {
		m := aResponse("bad.test", "203.0.113.1", 60)
		m.Rcode = rcode
		cases = append(cases, struct {
			name string
			msg  *dns.Msg
		}{dns.RcodeToString[rcode], m})
	}
	for _, tc := range cases {
		if c.Set(tc.name, tc.msg, "s", gen) {
			t.Errorf("Set(%s) succeeded, want false", tc.name)
		}
	}
	if c.Len() != 0 {
		t.Errorf("cache has %d entries after rejected sets", c.Len())
	}
}

func TestLRUEvictionAndConfigure(t *testing.T) {
	opts := defaultTestOptions()
	opts.MaxEntries = 2
	c, clock := newTestCache(t, opts)
	gen := c.Generation()
	if !c.Set("A", aResponse("a.test", "203.0.113.1", 60), "s", gen) {
		t.Fatal("Set A failed")
	}
	if !c.Set("B", aResponse("b.test", "203.0.113.2", 60), "s", gen) {
		t.Fatal("Set B failed")
	}
	clock.Advance(time.Second)
	if got := c.Get("A"); got.State != Fresh {
		t.Fatalf("A should be fresh")
	}
	if !c.Set("C", aResponse("c.test", "203.0.113.3", 60), "s", gen) {
		t.Fatal("Set C failed")
	}
	if got := c.Get("B"); got.State != Miss {
		t.Errorf("least recently used B should be evicted, got %v", got.State)
	}
	if got := c.Get("A"); got.State != Fresh {
		t.Errorf("A should remain after eviction")
	}
	stats := c.Snapshot()
	if stats.Entries != 2 || stats.Evictions == 0 {
		t.Errorf("stats = %+v", stats)
	}
	// Shrinking to one entry evicts the least recently used entry (C, because
	// A was accessed after C was inserted).
	c.Configure(1, time.Second, time.Minute, true, time.Minute)
	if c.Len() != 1 {
		t.Fatalf("len after shrink = %d, want 1", c.Len())
	}
	if got := c.Get("A"); got.State != Fresh {
		t.Errorf("A should be the retained recent entry, got %v", got.State)
	}
	if got := c.Get("C"); got.State != Miss {
		t.Errorf("C should have been evicted by shrink, got %v", got.State)
	}
}

func TestPrune(t *testing.T) {
	opts := defaultTestOptions()
	opts.MinTTL = 0
	opts.StaleTTL = 10 * time.Second
	c, clock := newTestCache(t, opts)
	gen := c.Generation()
	if !c.Set("stale", aResponse("s.test", "203.0.113.1", 5), "s", gen) {
		t.Fatal("Set stale failed")
	}
	if !c.Set("fresh", aResponse("f.test", "203.0.113.2", 100), "s", gen) {
		t.Fatal("Set fresh failed")
	}
	clock.Advance(14 * time.Second)
	if removed := c.Prune(); removed != 0 {
		t.Errorf("Prune too early removed %d", removed)
	}
	clock.Advance(2 * time.Second) // 16s total: stale entry fully expired
	if removed := c.Prune(); removed != 1 {
		t.Errorf("Prune removed %d, want 1", removed)
	}
	if c.Len() != 1 {
		t.Errorf("len after prune = %d, want 1", c.Len())
	}
	if got := c.Get("stale"); got.State != Miss {
		t.Errorf("pruned entry state = %v", got.State)
	}
	c.Configure(10, 10*time.Second, 120*time.Second, false, time.Minute)
	clock.Advance(101 * time.Second)
	if removed := c.Prune(); removed != 1 {
		t.Errorf("Prune with serve-stale disabled removed %d, want 1", removed)
	}
}

func TestKeyComposition(t *testing.T) {
	q := testQuestion("Example.TEST", dns.TypeA)
	q2 := testQuestion("example.test", dns.TypeA)
	if Key(q, false, "auto") != Key(q2, false, "auto") {
		t.Error("cache key should be case-insensitive")
	}
	if Key(q, false, "auto") == Key(q, true, "auto") {
		t.Error("DO bit must be part of the cache key")
	}
	if Key(q, false, "auto") == Key(q, false, "server:srv1") {
		t.Error("route must be part of the cache key")
	}
	if Key(q, false, "auto") == Key(testQuestion("example.test", dns.TypeAAAA), false, "auto") {
		t.Error("qtype must be part of the cache key")
	}

	base := KeyForQuery(q, QueryFlags{RD: true}, "auto")
	for name, flags := range map[string]QueryFlags{
		"do":   {DO: true, RD: true},
		"rd":   {},
		"cd":   {RD: true, CD: true},
		"edns": {RD: true, EDNS: true},
	} {
		if KeyForQuery(q, flags, "auto") == base {
			t.Errorf("%s request bit must be part of the cache key", name)
		}
	}
}

func TestEntryLifetimeUsesAllRecordTTLs(t *testing.T) {
	opts := defaultTestOptions()
	opts.ServeStale = false
	c, clock := newTestCache(t, opts)
	msg := aResponse("example.test", "203.0.113.10", 300)
	msg.Extra = []dns.RR{&dns.A{
		Hdr: dns.RR_Header{Name: "extra.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 10},
		A:   net.ParseIP("203.0.113.11").To4(),
	}}
	if !c.Set("all-ttl", msg, "s", c.Generation()) {
		t.Fatal("Set() failed")
	}
	clock.Advance(20 * time.Second)
	if got := c.Get("all-ttl"); got.State != Miss {
		t.Errorf("entry with a 10s additional record still fresh after 20s: %+v", got)
	}
}

func TestCNAMEOnlyNODATAClassifiedNegative(t *testing.T) {
	opts := defaultTestOptions()
	opts.ServeStale = false
	c, clock := newTestCache(t, opts)
	msg := cnameNodataResponse("alias.test", 3600, 3600, 60)
	if !c.Set("nodata", msg, "s", c.Generation()) {
		t.Fatal("Set() failed for CNAME-only NODATA")
	}
	clock.Advance(61 * time.Second)
	if got := c.Get("nodata"); got.State != Miss {
		t.Errorf("CNAME-only NODATA survived past its SOA negative TTL: %+v", got)
	}
}

func TestSetReplacesAndPreservesOPT(t *testing.T) {
	c, clock := newTestCache(t, defaultTestOptions())
	key := "replace"
	first := aResponse("replace.test", "203.0.113.1", 60)
	first.SetEdns0(1232, true)
	if !c.Set(key, first, "one", c.Generation()) {
		t.Fatal("Set first failed")
	}
	second := aResponse("replace.test", "203.0.113.2", 30)
	second.SetEdns0(1232, true)
	if !c.Set(key, second, "two", c.Generation()) {
		t.Fatal("Set second failed")
	}
	if c.Len() != 1 {
		t.Errorf("len = %d, want 1 after replace", c.Len())
	}
	clock.Advance(2 * time.Second)
	got := c.Get(key)
	if got.State != Fresh || got.Server != "two" || got.Msg.Answer[0].(*dns.A).A.String() != "203.0.113.2" {
		t.Fatalf("replaced entry = %+v", got)
	}
	if opt := got.Msg.IsEdns0(); opt == nil || opt.Do() != true {
		t.Errorf("DO bit lost after cache round trip")
	}
	if got.Msg.Answer[0].Header().Ttl != 28 {
		t.Errorf("replaced TTL = %d, want 28", got.Msg.Answer[0].Header().Ttl)
	}
}
