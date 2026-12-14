package dnsserver

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/cache"
	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/AxonFlix/KalyxDNS/internal/logstore"
	"github.com/AxonFlix/KalyxDNS/internal/router"
	"github.com/AxonFlix/KalyxDNS/internal/upstream"
	"github.com/miekg/dns"
)

// startTestUpstream starts a UDP+TCP DNS server on one loopback port.
func startTestUpstream(t *testing.T, handler dns.Handler) (addr string, port int) {
	t.Helper()
	var lastErr error
	for attempt := 0; attempt < 20; attempt++ {
		tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			lastErr = err
			continue
		}
		port = tcpLn.Addr().(*net.TCPAddr).Port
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
				t.Fatalf("test upstream did not start")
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
		return fmt.Sprintf("127.0.0.1:%d", port), port
	}
	t.Fatalf("could not start test upstream: %v", lastErr)
	return "", 0
}

func freePort(t *testing.T) int {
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
	t.Fatal("could not find a free TCP+UDP port")
	return 0
}

func occupyPort(t *testing.T) (addr string, release func()) {
	t.Helper()
	for attempt := 0; attempt < 30; attempt++ {
		udpConn, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		port := udpConn.LocalAddr().(*net.UDPAddr).Port
		tcpLn, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			_ = udpConn.Close()
			continue
		}
		var once sync.Once
		release = func() {
			once.Do(func() {
				_ = udpConn.Close()
				_ = tcpLn.Close()
			})
		}
		t.Cleanup(release)
		return fmt.Sprintf("127.0.0.1:%d", port), release
	}
	t.Fatal("could not occupy a port")
	return "", nil
}

func newReply(r *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(r)
	m.RecursionAvailable = true
	return m
}

func aRR(name, ip string, ttl uint32) dns.RR {
	return &dns.A{
		Hdr: dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ttl},
		A:   net.ParseIP(ip).To4(),
	}
}

func aaaaRR(name, ip string, ttl uint32) dns.RR {
	return &dns.AAAA{
		Hdr:  dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: ttl},
		AAAA: net.ParseIP(ip),
	}
}

// recordHandler answers A, AAAA and ANY queries from the supplied addresses.
func recordHandler(aIP, aaaaIP string, ttl uint32, calls *atomic.Int64) dns.HandlerFunc {
	return func(w dns.ResponseWriter, r *dns.Msg) {
		if calls != nil {
			calls.Add(1)
		}
		m := newReply(r)
		if len(r.Question) == 1 {
			q := r.Question[0]
			switch q.Qtype {
			case dns.TypeA:
				if aIP != "" {
					m.Answer = append(m.Answer, aRR(q.Name, aIP, ttl))
				}
			case dns.TypeAAAA:
				if aaaaIP != "" {
					m.Answer = append(m.Answer, aaaaRR(q.Name, aaaaIP, ttl))
				}
			case dns.TypeANY:
				if aIP != "" {
					m.Answer = append(m.Answer, aRR(q.Name, aIP, ttl))
				}
				if aaaaIP != "" {
					m.Answer = append(m.Answer, aaaaRR(q.Name, aaaaIP, ttl))
				}
			}
		}
		_ = w.WriteMsg(m)
	}
}

type testDNSSetup struct {
	Upstreams        []config.ServerConfig
	Rules            []config.Rule
	Settings         config.Settings
	Cache            cache.Options
	Logger           *log.Logger
	PrimaryAddr      string
	FallbackAddr     string
	MaxWorkers       int
	PortOwner        func(port int, network string) string
	FailThreshold    int
	HedgeDelay       time.Duration
	QueryTimeout     time.Duration
	EnforceElevation bool
	Elevated         bool
}

type dnsEnv struct {
	t        *testing.T
	server   *Server
	addr     string
	port     int
	logs     *logstore.Store
	cache    *cache.Cache
	pool     *upstream.Pool
	router   *router.Engine
	settings atomic.Pointer[config.Settings]
}

func (e *dnsEnv) setSettings(settings config.Settings) {
	copySettings := settings
	e.settings.Store(&copySettings)
}

func (e *dnsEnv) queryUDP(t *testing.T, name string, qtype uint16) *dns.Msg {
	t.Helper()
	return e.mustQuery(t, "udp", name, qtype)
}

func (e *dnsEnv) queryTCP(t *testing.T, name string, qtype uint16) *dns.Msg {
	t.Helper()
	return e.mustQuery(t, "tcp", name, qtype)
}

func (e *dnsEnv) mustQuery(t *testing.T, network, name string, qtype uint16) *dns.Msg {
	t.Helper()
	resp, err := e.exchange(network, name, qtype)
	if err != nil {
		t.Fatalf("%s query %s/%s failed: %v", network, name, dns.TypeToString[qtype], err)
	}
	return resp
}

func (e *dnsEnv) exchange(network, name string, qtype uint16) (*dns.Msg, error) {
	req := new(dns.Msg)
	req.SetQuestion(dns.Fqdn(name), qtype)
	req.Id = 0x4242
	req.RecursionDesired = true
	client := &dns.Client{Net: network, Timeout: 5 * time.Second}
	resp, _, err := client.Exchange(req, e.addr)
	return resp, err
}

func newTestDNSServer(t *testing.T, setup testDNSSetup) *dnsEnv {
	t.Helper()
	if setup.Settings.QueryTimeoutMs == 0 {
		setup.Settings = config.DefaultSettings()
	}
	if setup.Settings.RTTIntervalSec == 0 {
		setup.Settings.RTTIntervalSec = 3600
	}
	if setup.Settings.QueryTimeoutMs == 0 {
		setup.Settings.QueryTimeoutMs = 2000
	}
	if setup.Settings.HedgeMs == 0 {
		setup.Settings.HedgeMs = 100
	}
	if setup.Cache.MaxEntries == 0 {
		setup.Cache = cache.Options{
			MaxEntries: 1000,
			MinTTL:     0,
			MaxTTL:     time.Hour,
			ServeStale: true,
			StaleTTL:   10 * time.Minute,
		}
	}
	logger := setup.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	routerEngine, err := router.New(setup.Rules)
	if err != nil {
		t.Fatalf("router.New() error = %v", err)
	}
	ttlCache := cache.New(setup.Cache)
	logs := logstore.New(500)
	hedgeDelay := setup.HedgeDelay
	if hedgeDelay == 0 {
		hedgeDelay = time.Duration(setup.Settings.HedgeMs) * time.Millisecond
	}
	queryTimeout := setup.QueryTimeout
	if queryTimeout == 0 {
		queryTimeout = time.Duration(setup.Settings.QueryTimeoutMs) * time.Millisecond
	}
	pool := upstream.NewPool(upstream.PoolOptions{
		HedgeDelay:       hedgeDelay,
		QueryTimeout:     queryTimeout,
		ProbeName:        "probe.test.",
		ProbeTimeout:     500 * time.Millisecond,
		FailureThreshold: setup.FailThreshold,
		EWMAAlpha:        0.3,
		Logger:           logger,
	})
	if err := pool.SetServers(setup.Upstreams); err != nil {
		t.Fatalf("pool.SetServers() error = %v", err)
	}
	if setup.PrimaryAddr == "" {
		setup.PrimaryAddr = fmt.Sprintf("127.0.0.1:%d", freePort(t))
	}
	if setup.FallbackAddr == "" {
		fallbackPort := freePort(t)
		for fmt.Sprintf("127.0.0.1:%d", fallbackPort) == setup.PrimaryAddr {
			fallbackPort = freePort(t)
		}
		setup.FallbackAddr = fmt.Sprintf("127.0.0.1:%d", fallbackPort)
	}
	if setup.MaxWorkers == 0 {
		setup.MaxWorkers = 128
	}
	if setup.PortOwner == nil {
		setup.PortOwner = func(port int, network string) string {
			return fmt.Sprintf("PID 4242 (test-owner-%s-%d)", network, port)
		}
	}
	env := &dnsEnv{
		t:      t,
		logs:   logs,
		cache:  ttlCache,
		pool:   pool,
		router: routerEngine,
	}
	initial := setup.Settings
	env.settings.Store(&initial)
	env.server = New(Options{
		PrimaryAddr:      setup.PrimaryAddr,
		FallbackAddr:     setup.FallbackAddr,
		ListenIPv6:       false,
		MaxWorkers:       setup.MaxWorkers,
		AcquireTimeout:   500 * time.Millisecond,
		Pool:             pool,
		Cache:            ttlCache,
		Router:           routerEngine,
		Logs:             logs,
		GetSettings:      func() config.Settings { return *env.settings.Load() },
		Logger:           logger,
		PortOwner:        setup.PortOwner,
		EnforceElevation: setup.EnforceElevation,
		Elevated:         setup.Elevated,
	})
	if err := env.server.Start(context.Background()); err != nil {
		t.Fatalf("DNS server Start() error = %v", err)
	}
	rt := env.server.Runtime()
	env.addr = rt.EffectiveAddr
	env.port = rt.EffectivePort
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = env.server.Stop(ctx)
	})
	return env
}
