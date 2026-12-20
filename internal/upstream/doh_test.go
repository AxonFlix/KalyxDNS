package upstream

import (
	"context"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

func newDoHTestClient(t *testing.T, handler http.Handler, enableH2 bool) (*dohClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.EnableHTTP2 = enableH2
	srv.StartTLS()
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse httptest URL: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	cfg := config.ServerConfig{
		ID:        "test-doh",
		Name:      "Test DoH",
		Protocol:  config.ProtocolDoH,
		Address:   "https://example.com:" + u.Port() + "/dns-query",
		Bootstrap: []string{"127.0.0.1"},
		Enabled:   true,
	}
	client, err := NewClientWithOptions(cfg, ClientOptions{RootCAs: pool})
	if err != nil {
		t.Fatalf("NewClientWithOptions() error = %v", err)
	}
	doh, ok := client.(*dohClient)
	if !ok {
		t.Fatalf("client type = %T, want *dohClient", client)
	}
	return doh, srv
}

func TestDoHClientBootstrapHTTP2AndAnswer(t *testing.T) {
	var protoMajor atomic.Int32
	var requests atomic.Int64
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns-query" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "wrong method", http.StatusMethodNotAllowed)
			return
		}
		if got := r.Header.Get("Content-Type"); got != "application/dns-message" {
			http.Error(w, "bad content type: "+got, http.StatusUnsupportedMediaType)
			return
		}
		if got := r.Header.Get("Accept"); !strings.Contains(got, "application/dns-message") {
			http.Error(w, "bad accept: "+got, http.StatusNotAcceptable)
			return
		}
		protoMajor.Store(int32(r.ProtoMajor))
		requests.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		q := new(dns.Msg)
		if err := q.Unpack(body); err != nil {
			http.Error(w, "unpack", http.StatusBadRequest)
			return
		}
		resp := aReply(q, "203.0.113.44", 60)
		wire, err := resp.Pack()
		if err != nil {
			http.Error(w, "pack", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(wire)
	})
	client, _ := newDoHTestClient(t, handler, true)

	req := new(dns.Msg)
	req.SetQuestion("doh.example.test.", dns.TypeA)
	req.Id = 1234
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := client.Exchange(ctx, req)
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if resp.Id != 1234 {
		t.Errorf("response ID = %d, want 1234", resp.Id)
	}
	if len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "203.0.113.44" {
		t.Errorf("unexpected answer: %+v", resp.Answer)
	}
	if proto := protoMajor.Load(); proto != 2 {
		t.Errorf("DoH request used HTTP/%d, want HTTP/2", proto)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}

	// A second request must reuse the client (and its HTTP/2 connection).
	req2 := new(dns.Msg)
	req2.SetQuestion("second.doh.example.test.", dns.TypeA)
	resp2, err := client.Exchange(ctx, req2)
	if err != nil {
		t.Fatalf("second Exchange() error = %v", err)
	}
	if len(resp2.Answer) != 1 || requests.Load() != 2 {
		t.Errorf("second request failed: answers=%d requests=%d", len(resp2.Answer), requests.Load())
	}
	wantTarget := "127.0.0.1:" + client.port
	if len(client.targets) != 1 || client.targets[0] != wantTarget {
		t.Errorf("bootstrap targets = %v, want [%s]", client.targets, wantTarget)
	}
	if client.host != "example.com" {
		t.Errorf("logical host = %q, want example.com (used for TLS SNI)", client.host)
	}
	client.CloseIdleConnections()
}

func TestDoHClientRejectsBadResponses(t *testing.T) {
	t.Run("http status", func(t *testing.T) {
		client, _ := newDoHTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream busy", http.StatusServiceUnavailable)
		}), true)
		req := new(dns.Msg)
		req.SetQuestion("fail.test.", dns.TypeA)
		if _, err := client.Exchange(context.Background(), req); err == nil || !strings.Contains(err.Error(), "HTTP 503") || !strings.Contains(err.Error(), "upstream busy") {
			t.Errorf("error = %v, want HTTP 503 with body detail", err)
		}
	})

	t.Run("wrong response id", func(t *testing.T) {
		client, _ := newDoHTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			q := new(dns.Msg)
			_ = q.Unpack(body)
			resp := aReply(q, "203.0.113.1", 60)
			resp.Id = q.Id + 1
			wire, _ := resp.Pack()
			w.Header().Set("Content-Type", "application/dns-message")
			_, _ = w.Write(wire)
		}), true)
		req := new(dns.Msg)
		req.SetQuestion("id.test.", dns.TypeA)
		if _, err := client.Exchange(context.Background(), req); err == nil || !strings.Contains(err.Error(), "kimliği") {
			t.Errorf("error = %v, want response ID mismatch", err)
		}
	})

	t.Run("garbage body", func(t *testing.T) {
		client, _ := newDoHTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/dns-message")
			_, _ = w.Write([]byte("this is not a dns message"))
		}), true)
		req := new(dns.Msg)
		req.SetQuestion("garbage.test.", dns.TypeA)
		if _, err := client.Exchange(context.Background(), req); err == nil || !strings.Contains(err.Error(), "ayrıştırılamadı") {
			t.Errorf("error = %v, want unpack error", err)
		}
	})

	t.Run("context timeout", func(t *testing.T) {
		client, _ := newDoHTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
		}), true)
		req := new(dns.Msg)
		req.SetQuestion("slow.test.", dns.TypeA)
		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := client.Exchange(ctx, req)
		if err == nil {
			t.Fatal("Exchange succeeded despite timeout")
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("Exchange took %v after an 80ms timeout", elapsed)
		}
	})
}

func TestDoHClientSeparatesBootstrapTargets(t *testing.T) {
	cfg := config.ServerConfig{
		Name:      "Multi DoH",
		Protocol:  config.ProtocolDoH,
		Address:   "https://dns.example.test/dns-query",
		Bootstrap: []string{"192.0.2.10", "192.0.2.11"},
	}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	doh := client.(*dohClient)
	defer doh.CloseIdleConnections()
	if len(doh.targets) != 2 || doh.targets[0] != "192.0.2.10:443" || doh.targets[1] != "192.0.2.11:443" {
		t.Errorf("targets = %v", doh.targets)
	}
	if len(doh.routes) != 2 || doh.routes[0].transport == doh.routes[1].transport {
		t.Fatal("bootstrap targets share one HTTP transport; a stalled target could block failover")
	}
	for _, route := range doh.routes {
		if route.transport.ResponseHeaderTimeout <= 0 || route.transport.HTTP2 == nil || route.transport.HTTP2.SendPingTimeout <= 0 {
			t.Errorf("route %s is missing half-open connection timeouts", route.target)
		}
	}
}

func TestDoHClientPlainHTTPAndMissingBootstrapRejected(t *testing.T) {
	cfg := config.ServerConfig{ID: "x", Name: "X", Protocol: config.ProtocolDoH, Address: "http://dns.example.com/dns-query", Bootstrap: []string{"1.1.1.1"}}
	if _, err := NewClient(cfg); err == nil {
		t.Error("http:// DoH endpoint was accepted")
	}
	cfg.Address = "https://dns.example.com/dns-query"
	cfg.Bootstrap = nil
	if _, err := NewClient(cfg); err == nil {
		t.Error("DoH hostname without bootstrap was accepted")
	}
	cfg.Address = "https://1.1.1.1/dns-query"
	client, err := NewClient(cfg)
	if err != nil {
		t.Errorf("IP DoH endpoint without bootstrap rejected: %v", err)
	} else {
		client.(*dohClient).CloseIdleConnections()
	}
}
