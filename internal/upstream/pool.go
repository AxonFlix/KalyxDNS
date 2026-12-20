package upstream

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

// Health states tracked for each configured upstream.
const (
	HealthHealthy = "healthy"
	HealthDown    = "down"
)

var (
	// ErrNoServers is returned when no enabled upstream exists.
	ErrNoServers = errors.New("etkin upstream sunucu yok")
	// ErrServerNotFound is returned for an unknown server ID.
	ErrServerNotFound = errors.New("upstream sunucu bulunamadı")
	// ErrServerDisabled is returned when a rule targets a disabled server.
	ErrServerDisabled = errors.New("upstream sunucu pasif")
	// ErrNilRequest is returned for a nil DNS request.
	ErrNilRequest = errors.New("boş DNS isteği")
)

// RcodeError marks a syntactically valid DNS response with a retryable RCODE
// such as SERVFAIL or REFUSED.
type RcodeError struct {
	Rcode int
}

func (e *RcodeError) Error() string {
	return fmt.Sprintf("upstream %s döndürdü", rcodeName(e.Rcode))
}

func rcodeName(rcode int) string {
	if name, ok := dns.RcodeToString[rcode]; ok {
		return name
	}
	return fmt.Sprintf("RCODE%d", rcode)
}

// RetryableRcode reports whether a response code should trigger failover to
// another upstream rather than being returned to the client.
func RetryableRcode(rcode int) bool {
	switch rcode {
	case dns.RcodeServerFailure, dns.RcodeRefused, dns.RcodeFormatError, dns.RcodeNotImplemented:
		return true
	default:
		return false
	}
}

// Status is the runtime health record of one upstream server.
type Status struct {
	Health              string    `json:"health"`
	RTTMs               float64   `json:"rtt_ms"`
	HasRTT              bool      `json:"has_rtt"`
	LastRTTMs           float64   `json:"last_rtt_ms"`
	Successes           uint64    `json:"successes"`
	Failures            uint64    `json:"failures"`
	ConsecutiveFailures int       `json:"consecutive_failures"`
	ProbeCount          uint64    `json:"probe_count"`
	LastCheckedAt       time.Time `json:"last_checked_at"`
	LastError           string    `json:"last_error,omitempty"`
}

// ServerSnapshot couples the immutable configuration with a status snapshot.
type ServerSnapshot struct {
	Config config.ServerConfig
	Status Status
}

// QueryResult is a successful upstream answer and its origin.
type QueryResult struct {
	Msg        *dns.Msg
	ServerID   string
	ServerName string
}

// ClientFactory builds a Client for a server configuration.
type ClientFactory func(cfg config.ServerConfig) (Client, error)

// PoolOptions configures a Pool. Zero values select production defaults.
type PoolOptions struct {
	HedgeDelay       time.Duration
	QueryTimeout     time.Duration
	ProbeName        string
	ProbeTimeout     time.Duration
	FailureThreshold int
	EWMAAlpha        float64
	ClientFactory    ClientFactory
	Logger           *log.Logger
}

type upstreamServer struct {
	cfg    config.ServerConfig
	client Client
	mu     sync.RWMutex
	st     Status
}

type rankedServer struct {
	srv *upstreamServer
	st  Status
}

type attemptResult struct {
	srv  *upstreamServer
	resp *dns.Msg
	err  error
	dur  time.Duration
}

// Pool owns upstream clients and their health state.
type Pool struct {
	mu               sync.RWMutex
	servers          map[string]*upstreamServer
	order            []*upstreamServer
	hedgeDelay       time.Duration
	queryTimeout     time.Duration
	probeTimeout     time.Duration
	failureThreshold int
	alpha            float64
	probeName        string
	factory          ClientFactory
	logger           *log.Logger
	checkMu          sync.Mutex
}

// NewPool creates a pool with the provided options.
func NewPool(opts PoolOptions) *Pool {
	if opts.HedgeDelay <= 0 {
		opts.HedgeDelay = 300 * time.Millisecond
	}
	if opts.QueryTimeout <= 0 {
		opts.QueryTimeout = 4 * time.Second
	}
	if opts.QueryTimeout <= opts.HedgeDelay {
		opts.HedgeDelay = opts.QueryTimeout / 2
		if opts.HedgeDelay <= 0 {
			opts.HedgeDelay = time.Millisecond
			opts.QueryTimeout = 2 * time.Millisecond
		}
	}
	if opts.ProbeName == "" {
		opts.ProbeName = "example.com."
	}
	opts.ProbeName = dns.Fqdn(opts.ProbeName)
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = 2 * time.Second
		if opts.QueryTimeout < opts.ProbeTimeout {
			opts.ProbeTimeout = opts.QueryTimeout
		}
	}
	if opts.FailureThreshold <= 0 {
		opts.FailureThreshold = 3
	}
	if opts.EWMAAlpha <= 0 || opts.EWMAAlpha > 1 {
		opts.EWMAAlpha = 0.3
	}
	if opts.ClientFactory == nil {
		opts.ClientFactory = NewClient
	}
	return &Pool{
		servers:          make(map[string]*upstreamServer),
		hedgeDelay:       opts.HedgeDelay,
		queryTimeout:     opts.QueryTimeout,
		probeTimeout:     opts.ProbeTimeout,
		failureThreshold: opts.FailureThreshold,
		alpha:            opts.EWMAAlpha,
		probeName:        opts.ProbeName,
		factory:          opts.ClientFactory,
		logger:           opts.Logger,
	}
}

func (p *Pool) logf(format string, args ...any) {
	if p.logger != nil {
		p.logger.Printf(format, args...)
	}
}

func newStatus() Status {
	return Status{Health: HealthHealthy}
}

func sameWire(a, b config.ServerConfig) bool {
	if a.Protocol != b.Protocol || a.Address != b.Address || len(a.Bootstrap) != len(b.Bootstrap) {
		return false
	}
	for i := range a.Bootstrap {
		if a.Bootstrap[i] != b.Bootstrap[i] {
			return false
		}
	}
	return true
}

// SetServers replaces the complete server list. Clients are built before the
// swap so a construction failure leaves the previous pool untouched. Runtime
// health data is preserved for servers whose wire configuration is unchanged.
func (p *Pool) SetServers(list []config.ServerConfig) error {
	clients := make([]Client, len(list))
	seen := make(map[string]bool, len(list))
	for i, cfg := range list {
		id := strings.TrimSpace(cfg.ID)
		if id == "" {
			for j := 0; j < i; j++ {
				closeIdle(clients[j])
			}
			return fmt.Errorf("sunucu kimliği boş olamaz")
		}
		if seen[id] {
			for j := 0; j < i; j++ {
				closeIdle(clients[j])
			}
			return fmt.Errorf("yinelenen sunucu kimliği: %s", id)
		}
		seen[id] = true
		client, err := p.factory(cfg)
		if err != nil {
			for j := 0; j < i; j++ {
				closeIdle(clients[j])
			}
			return fmt.Errorf("sunucu %q istemcisi: %w", cfg.Name, err)
		}
		clients[i] = client
	}

	p.mu.Lock()
	old := p.servers
	newMap := make(map[string]*upstreamServer, len(list))
	newOrder := make([]*upstreamServer, 0, len(list))
	for i, cfg := range list {
		cfg = cfg.Clone()
		st := newStatus()
		if prev, ok := old[cfg.ID]; ok && sameWire(prev.cfg, cfg) {
			prev.mu.RLock()
			st = prev.st
			prev.mu.RUnlock()
		}
		us := &upstreamServer{cfg: cfg, client: clients[i], st: st}
		newMap[cfg.ID] = us
		newOrder = append(newOrder, us)
	}
	p.servers = newMap
	p.order = newOrder
	p.mu.Unlock()

	for _, prev := range old {
		closeIdle(prev.client)
	}
	return nil
}

// SetTiming updates hedge and overall query timeouts atomically.
func (p *Pool) SetTiming(hedgeDelay, queryTimeout time.Duration) {
	if hedgeDelay <= 0 {
		hedgeDelay = 300 * time.Millisecond
	}
	if queryTimeout <= 0 {
		queryTimeout = 4 * time.Second
	}
	if queryTimeout <= hedgeDelay {
		hedgeDelay = queryTimeout / 2
		if hedgeDelay <= 0 {
			hedgeDelay = time.Millisecond
			queryTimeout = 2 * time.Millisecond
		}
	}
	p.mu.Lock()
	p.hedgeDelay = hedgeDelay
	p.queryTimeout = queryTimeout
	p.probeTimeout = 2 * time.Second
	if queryTimeout < p.probeTimeout {
		p.probeTimeout = queryTimeout
	}
	p.mu.Unlock()
}

// Snapshot returns all configured servers in configuration order.
func (p *Pool) Snapshot() []ServerSnapshot {
	p.mu.RLock()
	order := append([]*upstreamServer(nil), p.order...)
	p.mu.RUnlock()
	out := make([]ServerSnapshot, 0, len(order))
	for _, srv := range order {
		out = append(out, ServerSnapshot{Config: srv.cfg, Status: srv.status()})
	}
	return out
}

func (s *upstreamServer) status() Status {
	s.mu.RLock()
	st := s.st
	s.mu.RUnlock()
	return st
}

func (p *Pool) candidates() []rankedServer {
	p.mu.RLock()
	order := append([]*upstreamServer(nil), p.order...)
	p.mu.RUnlock()
	out := make([]rankedServer, 0, len(order))
	for _, srv := range order {
		if !srv.cfg.Enabled {
			continue
		}
		out = append(out, rankedServer{srv: srv, st: srv.status()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].st, out[j].st
		ah, bh := a.Health == HealthHealthy, b.Health == HealthHealthy
		if ah != bh {
			return ah
		}
		if a.HasRTT != b.HasRTT {
			return a.HasRTT
		}
		if a.HasRTT && b.HasRTT && a.RTTMs != b.RTTMs {
			return a.RTTMs < b.RTTMs
		}
		return false
	})
	return out
}

// Best returns the lowest-EWMA healthy server. It returns false when every
// enabled server is currently degraded or no server is enabled.
func (p *Pool) Best() (ServerSnapshot, bool) {
	for _, cand := range p.candidates() {
		if cand.st.Health == HealthHealthy {
			return ServerSnapshot{Config: cand.srv.cfg, Status: cand.st}, true
		}
	}
	return ServerSnapshot{}, false
}

// Query resolves req through the best healthy servers with hedged failover.
// Degraded servers are used only as a last resort if no healthy server exists.
func (p *Pool) Query(ctx context.Context, req *dns.Msg) (QueryResult, error) {
	if req == nil {
		return QueryResult{}, ErrNilRequest
	}
	candidates := p.candidates()
	if len(candidates) == 0 {
		return QueryResult{}, ErrNoServers
	}
	return p.exchangeCandidates(ctx, req, candidates)
}

// QueryServer sends req strictly to one configured, enabled server. It is used
// by rules with an explicit server target.
func (p *Pool) QueryServer(ctx context.Context, serverID string, req *dns.Msg) (QueryResult, error) {
	if req == nil {
		return QueryResult{}, ErrNilRequest
	}
	if ctx == nil {
		ctx = context.Background()
	}
	parent := ctx
	p.mu.RLock()
	srv, ok := p.servers[serverID]
	timeout := p.queryTimeout
	p.mu.RUnlock()
	if !ok {
		return QueryResult{}, fmt.Errorf("%w: %s", ErrServerNotFound, serverID)
	}
	if !srv.cfg.Enabled {
		return QueryResult{}, fmt.Errorf("%w: %s", ErrServerDisabled, srv.cfg.Name)
	}
	attemptCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	query := req.Copy()
	query.Id = dns.Id()
	start := time.Now()
	resp, err := srv.client.Exchange(attemptCtx, query)
	dur := time.Since(start)
	if err == nil {
		if resp == nil {
			err = fmt.Errorf("boş yanıt")
		} else if RetryableRcode(resp.Rcode) {
			err = &RcodeError{Rcode: resp.Rcode}
		}
	}
	if err != nil && parent.Err() != nil {
		// The caller canceled or its own deadline expired; this is not a
		// signal that the upstream itself is unhealthy.
		return QueryResult{}, fmt.Errorf("sunucu %q: %w", srv.cfg.Name, parent.Err())
	}
	before := srv.status().Health
	p.recordQueryResult(srv, dur, err)
	after := srv.status().Health
	p.logTransition(srv, before, after, err, dur, false)
	if err != nil {
		return QueryResult{}, fmt.Errorf("sunucu %q: %w", srv.cfg.Name, err)
	}
	return QueryResult{Msg: resp, ServerID: srv.cfg.ID, ServerName: srv.cfg.Name}, nil
}

func (p *Pool) exchangeCandidates(parent context.Context, req *dns.Msg, cands []rankedServer) (QueryResult, error) {
	if len(cands) == 0 {
		return QueryResult{}, ErrNoServers
	}
	if parent == nil {
		parent = context.Background()
	}
	p.mu.RLock()
	timeout := p.queryTimeout
	hedgeDelay := p.hedgeDelay
	p.mu.RUnlock()

	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	results := make(chan attemptResult, len(cands))
	launched := 0
	active := 0
	activeServers := make(map[*upstreamServer]bool, len(cands))
	var hedgeTimer *time.Timer
	var hedgeC <-chan time.Time
	defer func() {
		if hedgeTimer != nil {
			hedgeTimer.Stop()
		}
	}()

	armHedge := func() {
		if hedgeTimer != nil {
			hedgeTimer.Stop()
		}
		hedgeC = nil
		if launched < len(cands) {
			hedgeTimer = time.NewTimer(hedgeDelay)
			hedgeC = hedgeTimer.C
		}
	}
	launchNext := func() {
		srv := cands[launched].srv
		launched++
		active++
		activeServers[srv] = true
		query := req.Copy()
		query.Id = dns.Id()
		go func(s *upstreamServer, q *dns.Msg) {
			start := time.Now()
			resp, err := s.client.Exchange(ctx, q)
			if err == nil {
				if resp == nil {
					err = fmt.Errorf("boş yanıt")
				} else if RetryableRcode(resp.Rcode) {
					err = &RcodeError{Rcode: resp.Rcode}
					resp = nil
				}
			}
			results <- attemptResult{srv: s, resp: resp, err: err, dur: time.Since(start)}
		}(srv, query)
	}

	launchNext()
	armHedge()

	var lastErr error
	for {
		select {
		case res := <-results:
			active--
			delete(activeServers, res.srv)
			if res.err == nil && res.resp != nil {
				p.recordQueryResult(res.srv, res.dur, nil)
				return QueryResult{Msg: res.resp, ServerID: res.srv.cfg.ID, ServerName: res.srv.cfg.Name}, nil
			}
			if res.err == nil {
				res.err = fmt.Errorf("boş yanıt")
			}
			if parent.Err() != nil {
				// Cancellation from the caller must not poison health state.
				return QueryResult{}, parent.Err()
			}
			before := res.srv.status().Health
			p.recordQueryResult(res.srv, res.dur, res.err)
			after := res.srv.status().Health
			p.logTransition(res.srv, before, after, res.err, res.dur, false)
			lastErr = res.err
			if launched < len(cands) {
				launchNext()
				armHedge()
				continue
			}
			if active == 0 {
				return QueryResult{}, fmt.Errorf("tüm upstream sunucuları başarısız: %w", lastErr)
			}
		case <-hedgeC:
			if active > 0 && launched < len(cands) {
				launchNext()
			}
			armHedge()
		case <-ctx.Done():
			if parent.Err() != nil {
				return QueryResult{}, parent.Err()
			}
			for srv := range activeServers {
				before := srv.status().Health
				p.recordQueryResult(srv, 0, ctx.Err())
				after := srv.status().Health
				p.logTransition(srv, before, after, ctx.Err(), 0, false)
			}
			if lastErr != nil {
				return QueryResult{}, fmt.Errorf("upstream zaman aşımı (%v); son hata: %w", ctx.Err(), lastErr)
			}
			return QueryResult{}, fmt.Errorf("upstream zaman aşımı: %w", ctx.Err())
		}
	}
}

func (p *Pool) recordQueryResult(srv *upstreamServer, rtt time.Duration, err error) {
	srv.mu.Lock()
	if err != nil {
		srv.st.Failures++
		srv.st.ConsecutiveFailures++
		srv.st.LastError = err.Error()
		if srv.st.ConsecutiveFailures >= p.failureThreshold {
			srv.st.Health = HealthDown
		}
	} else {
		srv.st.Successes++
		srv.st.ConsecutiveFailures = 0
		srv.st.LastError = ""
		srv.st.Health = HealthHealthy
		srv.st.LastRTTMs = float64(rtt) / float64(time.Millisecond)
	}
	srv.mu.Unlock()
	if shouldResetIdle(err) {
		// A stale HTTP/2 connection may survive network loss long enough to
		// poison every subsequent probe. Evict idle connections so the next
		// probe dials a fresh one.
		closeIdle(srv.client)
	}
}

func (p *Pool) recordProbe(srv *upstreamServer, rtt time.Duration, err error, now time.Time) {
	srv.mu.Lock()
	srv.st.ProbeCount++
	srv.st.LastCheckedAt = now.UTC()
	if err != nil {
		srv.st.Failures++
		srv.st.ConsecutiveFailures++
		srv.st.LastError = err.Error()
		if srv.st.ConsecutiveFailures >= p.failureThreshold {
			srv.st.Health = HealthDown
		}
	} else {
		ms := float64(rtt) / float64(time.Millisecond)
		srv.st.Successes++
		srv.st.ConsecutiveFailures = 0
		srv.st.LastError = ""
		srv.st.Health = HealthHealthy
		srv.st.LastRTTMs = ms
		if !srv.st.HasRTT {
			srv.st.RTTMs = ms
			srv.st.HasRTT = true
		} else {
			srv.st.RTTMs = p.alpha*ms + (1-p.alpha)*srv.st.RTTMs
		}
	}
	srv.mu.Unlock()
	if shouldResetIdle(err) {
		closeIdle(srv.client)
	}
}

func shouldResetIdle(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var rcodeErr *RcodeError
	return !errors.As(err, &rcodeErr)
}

func (p *Pool) logTransition(srv *upstreamServer, before, after string, err error, dur time.Duration, probe bool) {
	if before == after {
		return
	}
	kind := "sorgu"
	if probe {
		kind = "sağlık testi"
	}
	if after == HealthDown {
		p.logf("upstream %s çevrimdışı (%s): %v", srv.cfg.Name, kind, err)
	} else {
		p.logf("upstream %s tekrar sağlıklı (%s, %.0f ms)", srv.cfg.Name, kind, float64(dur)/float64(time.Millisecond))
	}
}

func (p *Pool) enabledServers() []*upstreamServer {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]*upstreamServer, 0, len(p.order))
	for _, srv := range p.order {
		if srv.cfg.Enabled {
			out = append(out, srv)
		}
	}
	return out
}

// CheckAll probes every enabled server once, measuring latency and updating
// EWMA scores. Concurrent invocations are serialized so an explicit "Check All"
// (or an immediate check after adding a server) never silently skips work; a
// waiting caller gives up if its context is cancelled.
func (p *Pool) CheckAll(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		if p.checkMu.TryLock() {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	defer p.checkMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	targets := p.enabledServers()
	if len(targets) == 0 {
		return nil
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, srv := range targets {
		wg.Add(1)
		go func(s *upstreamServer) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			p.checkServer(ctx, s)
		}(srv)
	}
	wg.Wait()
	return ctx.Err()
}

func (p *Pool) checkServer(parent context.Context, srv *upstreamServer) {
	probe := new(dns.Msg)
	probe.SetQuestion(p.probeName, dns.TypeA)
	probe.Id = dns.Id()
	probe.RecursionDesired = true
	p.mu.RLock()
	probeTimeout := p.probeTimeout
	p.mu.RUnlock()
	probeCtx, cancel := context.WithTimeout(parent, probeTimeout)
	defer cancel()
	start := time.Now()
	resp, err := srv.client.Exchange(probeCtx, probe)
	if err == nil {
		if resp == nil {
			err = fmt.Errorf("boş yanıt")
		} else if RetryableRcode(resp.Rcode) {
			err = &RcodeError{Rcode: resp.Rcode}
		}
	}
	if parent.Err() != nil {
		// The probe was aborted by the caller (shutdown or a superseding
		// check), not by the upstream. Do not change health statistics.
		return
	}
	dur := time.Since(start)
	before := srv.status().Health
	p.recordProbe(srv, dur, err, time.Now())
	after := srv.status().Health
	p.logTransition(srv, before, after, err, dur, true)
}

// CloseIdleConnections releases idle HTTP connections held by pooled clients.
// Active requests continue; the next request or health probe dials fresh
// connections. This is used after network adapter changes or resume.
func (p *Pool) CloseIdleConnections() {
	p.mu.RLock()
	order := append([]*upstreamServer(nil), p.order...)
	p.mu.RUnlock()
	for _, srv := range order {
		closeIdle(srv.client)
	}
}

// Close releases idle HTTP connections held by pooled clients.
func (p *Pool) Close() {
	p.CloseIdleConnections()
}
