// Package dnsserver implements the local UDP/TCP DNS listener, the query
// pipeline (rules -> cache -> upstream -> log) and live statistics.
package dnsserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/AxonFlix/KalyxDNS/internal/router"
	"github.com/AxonFlix/KalyxDNS/internal/upstream"
	"github.com/AxonFlix/KalyxDNS/internal/winnet"
	"github.com/miekg/dns"
)

// Endpoint describes one bound transport listener.
type Endpoint struct {
	Network string `json:"network"`
	Address string `json:"address"`
}

// RuntimeInfo describes the actual listeners selected at Start, after any
// fallback decision.
type RuntimeInfo struct {
	Endpoints      []Endpoint `json:"endpoints"`
	EffectiveAddr  string     `json:"effective_addr"`
	EffectivePort  int        `json:"effective_port"`
	FallbackUsed   bool       `json:"fallback_used"`
	FallbackOwner  string     `json:"fallback_owner,omitempty"`
	FallbackReason string     `json:"fallback_reason,omitempty"`
	IPv6Bound      bool       `json:"ipv6_bound"`
}

// Metrics holds live DNS pipeline counters.
type Metrics struct {
	Queries     uint64 `json:"queries"`
	Completed   uint64 `json:"completed"`
	Errors      uint64 `json:"errors"`
	Dropped     uint64 `json:"dropped"`
	Blocked     uint64 `json:"blocked"`
	Filtered    uint64 `json:"filtered"`
	CacheHits   uint64 `json:"cache_hits"`
	CacheMisses uint64 `json:"cache_misses"`
	StaleHits   uint64 `json:"stale_hits"`
}

type atomicMetrics struct {
	queries     atomic.Uint64
	completed   atomic.Uint64
	errors      atomic.Uint64
	dropped     atomic.Uint64
	blocked     atomic.Uint64
	filtered    atomic.Uint64
	cacheHits   atomic.Uint64
	cacheMisses atomic.Uint64
	staleHits   atomic.Uint64
}

// Options configures a Server. Dependencies may be nil in focused tests, in
// which case the corresponding stage is skipped (a nil Pool yields SERVFAIL).
type Options struct {
	PrimaryAddr    string
	FallbackAddr   string
	ListenIPv6     bool
	MaxWorkers     int
	AcquireTimeout time.Duration
	Pool           *upstream.Pool
	Cache          *cache.Cache
	Router         *router.Engine
	Logs           *logstore.Store
	GetSettings    func() config.Settings
	Logger         *log.Logger
	// PortOwner is injectable for tests. Nil uses winnet.LookupPortOwner.
	PortOwner func(port int, network string) string
	// EnforceElevation skips a privileged primary port (below 1024) when the
	// process is not elevated and falls back instead. Elevated is supplied by
	// the service layer so this package stays platform-neutral.
	EnforceElevation bool
	Elevated         bool
}

type boundPair struct {
	udp net.PacketConn
	tcp net.Listener
}

func (b *boundPair) close() {
	if b == nil {
		return
	}
	if b.udp != nil {
		_ = b.udp.Close()
	}
	if b.tcp != nil {
		_ = b.tcp.Close()
	}
}

// Server is the local DNS listener and pipeline.
type Server struct {
	opts Options

	mu             sync.Mutex
	ctx            context.Context
	cancel         context.CancelFunc
	started        bool
	sem            chan struct{}
	refreshSem     chan struct{}
	dnsServers     []*dns.Server
	wg             sync.WaitGroup
	endpoints      []Endpoint
	effectiveAddr  string
	effectivePort  int
	fallbackUsed   bool
	fallbackOwner  string
	fallbackReason string
	ipv6Bound      bool

	metrics atomicMetrics
}

// New creates a Server with defaults applied to zero option values.
func New(opts Options) *Server {
	if strings.TrimSpace(opts.PrimaryAddr) == "" {
		opts.PrimaryAddr = "127.0.0.1:53"
	}
	if strings.TrimSpace(opts.FallbackAddr) == "" {
		opts.FallbackAddr = "127.0.0.1:5353"
	}
	if opts.MaxWorkers <= 0 {
		opts.MaxWorkers = 512
	}
	if opts.AcquireTimeout <= 0 {
		opts.AcquireTimeout = 750 * time.Millisecond
	}
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.GetSettings == nil {
		opts.GetSettings = func() config.Settings { return config.DefaultSettings() }
	}
	if opts.PortOwner == nil {
		opts.PortOwner = winnet.LookupPortOwner
	}
	refreshWorkers := opts.MaxWorkers / 4
	if refreshWorkers < 4 {
		refreshWorkers = 4
	}
	if refreshWorkers > 64 {
		refreshWorkers = 64
	}
	return &Server{
		opts:       opts,
		sem:        make(chan struct{}, opts.MaxWorkers),
		refreshSem: make(chan struct{}, refreshWorkers),
	}
}

func (s *Server) logf(format string, args ...any) {
	s.opts.Logger.Printf(format, args...)
}

func portOf(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}

func bindPair(addr string) (*boundPair, error) {
	udpConn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, fmt.Errorf("UDP %s: %w", addr, err)
	}
	tcpListener, err := net.Listen("tcp", addr)
	if err != nil {
		_ = udpConn.Close()
		return nil, fmt.Errorf("TCP %s: %w", addr, err)
	}
	return &boundPair{udp: udpConn, tcp: tcpListener}, nil
}

func isIPv6Literal(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.To4() == nil
}

func (s *Server) describeOwner(port int) string {
	if port == 0 {
		return ""
	}
	parts := make([]string, 0, 2)
	for _, network := range []string{"udp", "tcp"} {
		if owner := s.opts.PortOwner(port, network); owner != "" {
			parts = append(parts, fmt.Sprintf("%s: %s", strings.ToUpper(network), owner))
		}
	}
	return strings.Join(parts, ", ")
}

// Start binds the configured listeners and begins serving. If the primary
// address cannot be bound, it logs the probable port owner and falls back to
// the configured fallback address. IPv6 binding failures are non-fatal.
func (s *Server) Start(parent context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return fmt.Errorf("DNS sunucusu zaten çalışıyor")
	}
	if parent == nil {
		parent = context.Background()
	}

	// Decide this before binding: an unelevated server must not race another
	// process for a privileged primary port that it is not going to keep.
	privilegedWithoutElevation := s.opts.EnforceElevation && !s.opts.Elevated && portOf(s.opts.PrimaryAddr) < 1024
	var pair *boundPair
	var err error
	if privilegedWithoutElevation {
		err = fmt.Errorf("ayrıcalıklı port için yönetici izni gerekli")
	} else {
		pair, err = bindPair(s.opts.PrimaryAddr)
	}
	fallbackUsed := false
	fallbackOwner := ""
	fallbackReason := ""
	if err != nil {
		primaryPort := portOf(s.opts.PrimaryAddr)
		owner := ""
		if privilegedWithoutElevation {
			fallbackReason = fmt.Sprintf("%d portu yönetici izni olmadan kullanılamaz", primaryPort)
			s.logf("DNS birincil adresi %s yönetici izni olmadan kullanılamaz; yedek adres denenecek", s.opts.PrimaryAddr)
		} else {
			owner = s.describeOwner(primaryPort)
			fallbackReason = fmt.Sprintf("birincil dinleme adresi %s kullanılamıyor", s.opts.PrimaryAddr)
			if owner != "" {
				fallbackReason += " (port sahibi: " + owner + ")"
				s.logf("DNS birincil adresi %s kullanılamıyor (%v). Port sahibi: %s", s.opts.PrimaryAddr, err, owner)
			} else {
				s.logf("DNS birincil adresi %s kullanılamıyor (%v). Port sahibi tespit edilemedi; yönetici yetkisi gerekebilir.", s.opts.PrimaryAddr, err)
			}
		}
		if s.opts.FallbackAddr == "" || s.opts.FallbackAddr == s.opts.PrimaryAddr {
			if owner != "" {
				return fmt.Errorf("DNS birincil adresi %s bağlanamadı (%v); port sahibi: %s", s.opts.PrimaryAddr, err, owner)
			}
			return fmt.Errorf("DNS birincil adresi %s bağlanamadı: %w", s.opts.PrimaryAddr, err)
		}
		fallback, fbErr := bindPair(s.opts.FallbackAddr)
		if fbErr != nil {
			// Windows Search/mDNS commonly owns UDP 5353, so the configured
			// fallback can be unavailable on an ordinary desktop. Keep the
			// local proxy usable on a temporary loopback port instead of
			// aborting the whole application; system DNS takeover remains
			// unavailable in this mode either way.
			s.logf("Yedek dinleme adresi %s kullanılamadı (%v); geçici loopback portu denenecek", s.opts.FallbackAddr, fbErr)
			temporary, tempErr := bindPair("127.0.0.1:0")
			if tempErr != nil {
				return fmt.Errorf("DNS birincil adresi bağlanamadı (%v); yedek adres %s de bağlanamadı: %w", err, s.opts.FallbackAddr, fbErr)
			}
			pair = temporary
			fallbackUsed = true
			fallbackOwner = owner
			if fallbackReason != "" {
				fallbackReason += "; "
			}
			fallbackReason += fmt.Sprintf("yapılandırılan yedek adres %s kullanılamadı; geçici loopback portu etkin", s.opts.FallbackAddr)
			s.logf("Geçici yedek dinleme adresi etkin: %s", temporary.udp.LocalAddr().String())
		} else {
			s.logf("Yedek dinleme adresine geçildi: %s", s.opts.FallbackAddr)
			pair = fallback
			fallbackUsed = true
			fallbackOwner = owner
		}
	}

	primaryHost, primaryPort, err := net.SplitHostPort(pair.udp.LocalAddr().String())
	if err != nil {
		pair.close()
		return fmt.Errorf("DNS bağlı adres çözümlenemedi: %w", err)
	}
	pairs := []*boundPair{pair}
	ipv6Bound := false
	if s.opts.ListenIPv6 && !isIPv6Literal(primaryHost) {
		v6Addr := net.JoinHostPort("::1", primaryPort)
		v6Pair, v6Err := bindPair(v6Addr)
		if v6Err != nil {
			s.logf("IPv6 dinleyicisi %s başlatılamadı, atlanıyor: %v", v6Addr, v6Err)
		} else {
			pairs = append(pairs, v6Pair)
			ipv6Bound = true
		}
	}

	ctx, cancel := context.WithCancel(parent)
	startedCh := make(chan struct{}, len(pairs)*2)
	type launchedServer struct {
		srv  *dns.Server
		kind string
	}
	var launched []launchedServer
	for _, p := range pairs {
		udpSrv := &dns.Server{
			PacketConn:        p.udp,
			Net:               "udp",
			Handler:           s,
			UDPSize:           4096,
			ReadTimeout:       5 * time.Second,
			WriteTimeout:      5 * time.Second,
			NotifyStartedFunc: func() { startedCh <- struct{}{} },
		}
		tcpSrv := &dns.Server{
			Listener:          p.tcp,
			Net:               "tcp",
			Handler:           s,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      10 * time.Second,
			IdleTimeout:       func() time.Duration { return 30 * time.Second },
			MaxTCPQueries:     128,
			NotifyStartedFunc: func() { startedCh <- struct{}{} },
		}
		launched = append(launched, launchedServer{srv: udpSrv, kind: "UDP"}, launchedServer{srv: tcpSrv, kind: "TCP"})
	}

	s.ctx = ctx
	s.cancel = cancel
	s.dnsServers = s.dnsServers[:0]
	for _, ls := range launched {
		s.dnsServers = append(s.dnsServers, ls.srv)
		s.wg.Add(1)
		go func(ds *dns.Server, kind string) {
			defer s.wg.Done()
			if serveErr := ds.ActivateAndServe(); serveErr != nil && ctx.Err() == nil {
				s.logf("DNS %s sunucusu beklenmedik şekilde durdu: %v", kind, serveErr)
			}
		}(ls.srv, ls.kind)
	}

	expected := len(launched)
	got := 0
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for got < expected {
		select {
		case <-startedCh:
			got++
		case <-timer.C:
			cancel()
			for _, p := range pairs {
				_ = p.udp.Close()
				_ = p.tcp.Close()
			}
			s.dnsServers = nil
			return fmt.Errorf("DNS dinleyicileri zamanında başlatılamadı")
		}
	}

	endpoints := make([]Endpoint, 0, len(pairs)*2)
	for _, p := range pairs {
		endpoints = append(endpoints,
			Endpoint{Network: "udp", Address: p.udp.LocalAddr().String()},
			Endpoint{Network: "tcp", Address: p.tcp.Addr().String()},
		)
	}
	s.endpoints = endpoints
	s.effectiveAddr = net.JoinHostPort(primaryHost, primaryPort)
	s.effectivePort = portOf(s.effectiveAddr)
	s.fallbackUsed = fallbackUsed
	s.fallbackOwner = fallbackOwner
	s.fallbackReason = fallbackReason
	s.ipv6Bound = ipv6Bound
	s.started = true

	msg := fmt.Sprintf("DNS dinleyicisi hazır: %s (UDP+TCP)", s.effectiveAddr)
	if ipv6Bound {
		msg += fmt.Sprintf(", [::1]:%s (UDP+TCP)", primaryPort)
	}
	if fallbackUsed {
		msg += " [YEDEK PORT]"
	}
	s.logf("%s", msg)
	return nil
}

// Stop shuts down every listener and waits for serving goroutines.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	servers := append([]*dns.Server(nil), s.dnsServers...)
	cancel := s.cancel
	wasStarted := s.started
	s.started = false
	s.cancel = nil
	s.mu.Unlock()
	if !wasStarted {
		return nil
	}
	if ctx == nil {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
	}
	if cancel != nil {
		cancel()
	}
	var errs []error
	for _, ds := range servers {
		if err := ds.ShutdownContext(ctx); err != nil && !errors.Is(err, context.Canceled) {
			errs = append(errs, err)
		}
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		errs = append(errs, ctx.Err())
	}
	if len(errs) > 0 {
		return fmt.Errorf("DNS sunucusu durdurulurken hata: %w", errors.Join(errs...))
	}
	return nil
}

// Runtime returns information about the listeners bound by Start.
func (s *Server) Runtime() RuntimeInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return RuntimeInfo{
		Endpoints:      append([]Endpoint(nil), s.endpoints...),
		EffectiveAddr:  s.effectiveAddr,
		EffectivePort:  s.effectivePort,
		FallbackUsed:   s.fallbackUsed,
		FallbackOwner:  s.fallbackOwner,
		FallbackReason: s.fallbackReason,
		IPv6Bound:      s.ipv6Bound,
	}
}

// Metrics returns a snapshot of the live pipeline counters.
func (s *Server) Metrics() Metrics {
	return Metrics{
		Queries:     s.metrics.queries.Load(),
		Completed:   s.metrics.completed.Load(),
		Errors:      s.metrics.errors.Load(),
		Dropped:     s.metrics.dropped.Load(),
		Blocked:     s.metrics.blocked.Load(),
		Filtered:    s.metrics.filtered.Load(),
		CacheHits:   s.metrics.cacheHits.Load(),
		CacheMisses: s.metrics.cacheMisses.Load(),
		StaleHits:   s.metrics.staleHits.Load(),
	}
}
