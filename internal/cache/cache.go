// Package cache implements a TTL-aware in-memory DNS answer cache with LRU
// eviction and RFC 8767 serve-stale support.
package cache

import (
	"container/list"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// LookupState describes the outcome of a cache lookup.
type LookupState int

const (
	// Miss means no usable entry exists.
	Miss LookupState = iota
	// Fresh means the entry is still within its TTL.
	Fresh
	// Stale means the entry has expired but may still be served per RFC 8767.
	Stale
)

func (s LookupState) String() string {
	switch s {
	case Fresh:
		return "hit"
	case Stale:
		return "stale"
	default:
		return "miss"
	}
}

// StaleAnswerTTL is the TTL placed on records served from an expired entry.
// RFC 8767 recommends a short TTL (30 seconds or less) for stale answers.
const StaleAnswerTTL uint32 = 30

// Stats is a point-in-time cache statistics snapshot.
type Stats struct {
	Entries      int    `json:"entries"`
	MaxEntries   int    `json:"max_entries"`
	Hits         uint64 `json:"hits"`
	Misses       uint64 `json:"misses"`
	StaleHits    uint64 `json:"stale_hits"`
	Sets         uint64 `json:"sets"`
	NegativeSets uint64 `json:"negative_sets"`
	Evictions    uint64 `json:"evictions"`
	Refreshes    uint64 `json:"refreshes"`
	Pruned       uint64 `json:"pruned"`
}

// Lookup is the result of Get.
type Lookup struct {
	Msg    *dns.Msg
	State  LookupState
	Server string
}

// Options configures a Cache.
type Options struct {
	MaxEntries int
	MinTTL     time.Duration
	MaxTTL     time.Duration
	ServeStale bool
	StaleTTL   time.Duration
	// Now is injectable for deterministic tests. Defaults to time.Now.
	Now func() time.Time
}

type entry struct {
	key        string
	msg        *dns.Msg
	server     string
	storedAt   time.Time
	expiresAt  time.Time
	staleUntil time.Time
	negative   bool
	refreshing bool
	elem       *list.Element
}

// Cache is a concurrency-safe DNS cache. The zero value is not usable; call New.
type Cache struct {
	mu         sync.Mutex
	entries    map[string]*entry
	lru        *list.List
	maxEntries int
	minTTL     time.Duration
	maxTTL     time.Duration
	serveStale bool
	staleTTL   time.Duration
	now        func() time.Time
	gen        uint64
	stats      Stats
}

// New creates a cache with sane defaults applied to zero option values.
func New(opts Options) *Cache {
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = 5000
	}
	if opts.MaxTTL <= 0 {
		opts.MaxTTL = time.Hour
	}
	if opts.MinTTL < 0 {
		opts.MinTTL = 0
	}
	if opts.MinTTL > opts.MaxTTL {
		opts.MinTTL = opts.MaxTTL
	}
	if opts.StaleTTL <= 0 {
		opts.StaleTTL = 12 * time.Hour
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Cache{
		entries:    make(map[string]*entry),
		lru:        list.New(),
		maxEntries: opts.MaxEntries,
		minTTL:     opts.MinTTL,
		maxTTL:     opts.MaxTTL,
		serveStale: opts.ServeStale,
		staleTTL:   opts.StaleTTL,
		now:        opts.Now,
	}
}

// QueryFlags captures request bits that change upstream semantics and response
// shape. They are part of the cache key so an answer produced for one request
// mode is never served to an incompatible query.
type QueryFlags struct {
	DO   bool
	RD   bool
	CD   bool
	EDNS bool
}

// KeyForQuery builds a cache key including all query modes that affect the
// response. The route tag keeps answers for different rule targets apart.
func KeyForQuery(q dns.Question, flags QueryFlags, route string) string {
	name := strings.ToLower(q.Name)
	if name == "" {
		name = "."
	}
	return fmt.Sprintf("%s|%d|%d|%t|%t|%t|%t|%s",
		name, q.Qtype, q.Qclass, flags.DO, flags.RD, flags.CD, flags.EDNS, route)
}

// Key builds a cache key from the DNS question, the EDNS DO bit and a routing
// tag. It is retained for callers that only distinguish the classic query mode.
func Key(q dns.Question, doBit bool, route string) string {
	return KeyForQuery(q, QueryFlags{DO: doBit, RD: true, EDNS: doBit}, route)
}

// Get looks up key. Fresh answers have their TTLs decremented by their age.
// Expired entries within the stale window are returned with a short TTL.
func (c *Cache) Get(key string) Lookup {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		c.stats.Misses++
		return Lookup{State: Miss}
	}
	now := c.now()
	if now.Before(e.expiresAt) {
		c.stats.Hits++
		c.lru.MoveToFront(e.elem)
		msg := e.msg.Copy()
		age := uint32(now.Sub(e.storedAt) / time.Second)
		adjustTTLs(msg, func(ttl uint32) uint32 {
			if ttl > age {
				return ttl - age
			}
			return 1
		})
		return Lookup{Msg: msg, State: Fresh, Server: e.server}
	}
	if c.serveStale && now.Before(e.staleUntil) {
		c.stats.StaleHits++
		c.lru.MoveToFront(e.elem)
		msg := e.msg.Copy()
		adjustTTLs(msg, func(uint32) uint32 { return StaleAnswerTTL })
		return Lookup{Msg: msg, State: Stale, Server: e.server}
	}
	c.removeLocked(e)
	c.stats.Misses++
	return Lookup{State: Miss}
}

// BeginRefresh marks a stale entry as being refreshed. It returns the cache
// generation that must be passed to Set. Only one goroutine can refresh an
// entry at a time. The returned boolean is false if the entry is missing, not
// stale, already refreshing, or serve-stale is disabled.
func (c *Cache) BeginRefresh(key string) (generation uint64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, exists := c.entries[key]
	if !exists || e.refreshing || !c.serveStale {
		return 0, false
	}
	now := c.now()
	if now.Before(e.expiresAt) || !now.Before(e.staleUntil) {
		return 0, false
	}
	e.refreshing = true
	c.stats.Refreshes++
	return c.gen, true
}

// EndRefresh clears the refresh marker after a failed background refresh. The
// generation guard makes it a no-op if the cache was flushed meanwhile, so a
// late refresh failure can never clear the marker of a newer entry.
func (c *Cache) EndRefresh(key string, generation uint64) {
	c.mu.Lock()
	if c.gen != generation {
		c.mu.Unlock()
		return
	}
	if e, ok := c.entries[key]; ok {
		e.refreshing = false
	}
	c.mu.Unlock()
}

// Set stores a copy of msg. Id is zeroed so cached messages are independent of
// the client that triggered them. The generation check prevents a slow
// background refresh from repopulating a cache that was flushed meanwhile.
func (c *Cache) Set(key string, msg *dns.Msg, server string, generation uint64) bool {
	if msg == nil || !msg.Response || msg.Truncated {
		return false
	}
	if msg.Rcode != dns.RcodeSuccess && msg.Rcode != dns.RcodeNameError {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != generation || c.maxEntries <= 0 {
		return false
	}
	now := c.now()
	stored := msg.Copy()
	stored.Id = 0
	ttl, negative, ok := c.prepareStoredMessage(stored)
	if !ok {
		return false
	}
	expires := now.Add(time.Duration(ttl) * time.Second)
	ne := &entry{
		key:        key,
		msg:        stored,
		server:     server,
		storedAt:   now,
		expiresAt:  expires,
		staleUntil: expires.Add(c.staleTTL),
		negative:   negative,
	}
	if old, exists := c.entries[key]; exists {
		ne.elem = old.elem
		*old = *ne
		c.lru.MoveToFront(old.elem)
	} else {
		ne.elem = c.lru.PushFront(ne)
		c.entries[key] = ne
	}
	c.stats.Sets++
	if negative {
		c.stats.NegativeSets++
	}
	for len(c.entries) > c.maxEntries {
		back := c.lru.Back()
		if back == nil {
			break
		}
		c.removeLocked(back.Value.(*entry))
		c.stats.Evictions++
	}
	return true
}

// prepareStoredMessage clamps TTLs and computes the entry lifetime. It returns
// false for responses that must not be cached (e.g. NODATA without an SOA).
func (c *Cache) prepareStoredMessage(msg *dns.Msg) (ttl uint32, negative bool, ok bool) {
	minSec := uint32(c.minTTL / time.Second)
	maxSec := uint32(c.maxTTL / time.Second)
	if minSec > maxSec {
		minSec = maxSec
	}
	negative = msg.Rcode == dns.RcodeNameError || !hasTerminalAnswer(msg)
	haveAll := false
	var allMin uint32
	clampSection := func(rrs []dns.RR) {
		for _, rr := range rrs {
			if rr == nil {
				continue
			}
			if _, isOPT := rr.(*dns.OPT); isOPT {
				continue
			}
			t := clampTTL(rr.Header().Ttl, minSec, maxSec)
			rr.Header().Ttl = t
			if !haveAll || t < allMin {
				allMin = t
				haveAll = true
			}
		}
	}
	clampSection(msg.Answer)
	clampSection(msg.Ns)
	clampSection(msg.Extra)

	if negative {
		var soa *dns.SOA
		for _, rr := range msg.Ns {
			if s, isSOA := rr.(*dns.SOA); isSOA {
				soa = s
				break
			}
		}
		if soa == nil {
			return 0, true, false
		}
		negTTL := soa.Hdr.Ttl
		if soa.Minttl < negTTL {
			negTTL = soa.Minttl
		}
		ttl = clampTTL(negTTL, minSec, maxSec)
		if haveAll && allMin < ttl {
			// A CNAME chain or any other record with a shorter TTL bounds how
			// long the whole cached response can be served safely.
			ttl = allMin
		}
		if ttl == 0 {
			return 0, true, false
		}
		// RFC 2308: the SOA TTL returned to clients must reflect the negative
		// cache lifetime, not the potentially much larger original SOA TTL.
		soa.Hdr.Ttl = ttl
		return ttl, true, true
	}
	if !haveAll || allMin == 0 {
		return 0, false, false
	}
	return allMin, false, true
}

// hasTerminalAnswer distinguishes a positive answer from NODATA. A CNAME or
// DNAME chain without a final RR of the requested type is still NODATA when the
// response carries an authority SOA.
func hasTerminalAnswer(msg *dns.Msg) bool {
	if msg == nil || len(msg.Answer) == 0 {
		return false
	}
	if len(msg.Question) != 1 {
		return true
	}
	qtype := msg.Question[0].Qtype
	if qtype == dns.TypeANY {
		return true
	}
	for _, rr := range msg.Answer {
		if rr != nil && rr.Header().Rrtype == qtype {
			return true
		}
	}
	return false
}

func clampTTL(ttl, min, max uint32) uint32 {
	if ttl < min {
		ttl = min
	}
	if ttl > max {
		ttl = max
	}
	return ttl
}

func adjustTTLs(msg *dns.Msg, fn func(uint32) uint32) {
	if msg == nil {
		return
	}
	for _, section := range [][]dns.RR{msg.Answer, msg.Ns, msg.Extra} {
		for _, rr := range section {
			if rr == nil {
				continue
			}
			if _, isOPT := rr.(*dns.OPT); isOPT {
				continue
			}
			rr.Header().Ttl = fn(rr.Header().Ttl)
		}
	}
}

func (c *Cache) removeLocked(e *entry) {
	if e == nil {
		return
	}
	if e.elem != nil {
		c.lru.Remove(e.elem)
	}
	delete(c.entries, e.key)
}

// Flush removes all entries and increments the cache generation. Cumulative
// statistics are kept; the current entry count drops to zero.
func (c *Cache) Flush() {
	c.mu.Lock()
	c.entries = make(map[string]*entry)
	c.lru.Init()
	c.gen++
	c.mu.Unlock()
}

// Generation returns the current flush generation.
func (c *Cache) Generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// Configure applies new limits. Shrinking the cache evicts least-recently-used
// entries immediately.
func (c *Cache) Configure(maxEntries int, minTTL, maxTTL time.Duration, serveStale bool, staleTTL time.Duration) {
	if maxEntries < 1 {
		maxEntries = 1
	}
	if maxTTL <= 0 {
		maxTTL = time.Hour
	}
	if minTTL < 0 {
		minTTL = 0
	}
	if minTTL > maxTTL {
		minTTL = maxTTL
	}
	if staleTTL <= 0 {
		staleTTL = 12 * time.Hour
	}
	c.mu.Lock()
	c.maxEntries = maxEntries
	c.minTTL = minTTL
	c.maxTTL = maxTTL
	c.serveStale = serveStale
	c.staleTTL = staleTTL
	for len(c.entries) > c.maxEntries {
		back := c.lru.Back()
		if back == nil {
			break
		}
		c.removeLocked(back.Value.(*entry))
		c.stats.Evictions++
	}
	c.mu.Unlock()
}

// Prune drops entries whose stale window has passed (or all expired entries
// when serve-stale is disabled). It is safe to call periodically.
func (c *Cache) Prune() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	removed := 0
	for _, e := range c.entries {
		expired := !now.Before(e.staleUntil)
		if !c.serveStale && !now.Before(e.expiresAt) {
			expired = true
		}
		if expired {
			c.removeLocked(e)
			removed++
		}
	}
	c.stats.Pruned += uint64(removed)
	return removed
}

// Len returns the current number of entries.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Snapshot returns current statistics.
func (c *Cache) Snapshot() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.stats
	s.Entries = len(c.entries)
	s.MaxEntries = c.maxEntries
	return s
}

// LookupServer returns the upstream server associated with an existing entry.
func (c *Cache) LookupServer(key string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		return e.server
	}
	return ""
}

// FormatKeyDebug is a helper used in logs/tests to describe a question key.
func FormatKeyDebug(qname string, qtype uint16, route string) string {
	return strconv.Quote(strings.ToLower(qname)) + "/" + dns.TypeToString[qtype] + "/" + route
}
