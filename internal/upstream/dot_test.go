package upstream

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

func TestDoTClientBootstrapTLS(t *testing.T) {
	cert, roots := makeTestCertificate(t, []string{"dot.kalyx.test"}, []net.IP{net.ParseIP("127.0.0.1")})
	calls := &atomicInt64{}
	_, port := startLocalDoT(t, cert, aHandler("203.0.113.53", 60, calls))

	cfg := config.ServerConfig{
		ID:        "test-dot",
		Name:      "Test DoT",
		Protocol:  config.ProtocolDoT,
		Address:   "dot.kalyx.test:" + port,
		Bootstrap: []string{"127.0.0.1"},
		Enabled:   true,
	}
	client, err := NewClientWithOptions(cfg, ClientOptions{RootCAs: roots})
	if err != nil {
		t.Fatalf("NewClientWithOptions() error = %v", err)
	}
	dot, ok := client.(*dotClient)
	if !ok {
		t.Fatalf("client type = %T, want *dotClient", client)
	}
	if len(dot.targets) != 1 || dot.targets[0] != "127.0.0.1:"+port {
		t.Errorf("DoT targets = %v, want [127.0.0.1:%s]", dot.targets, port)
	}
	if dot.host != "dot.kalyx.test" {
		t.Errorf("DoT SNI host = %q, want dot.kalyx.test", dot.host)
	}

	req := new(dns.Msg)
	req.SetQuestion("dot.example.test.", dns.TypeA)
	req.Id = 4321
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := client.Exchange(ctx, req)
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if resp.Id != 4321 {
		t.Errorf("response ID = %d, want 4321", resp.Id)
	}
	if len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "203.0.113.53" {
		t.Errorf("unexpected answer: %+v", resp.Answer)
	}
	if calls.Load() != 1 {
		t.Errorf("DoT server calls = %d, want 1", calls.Load())
	}

	// A second query also succeeds over the bootstrap-only path.
	req2 := new(dns.Msg)
	req2.SetQuestion("second.dot.example.test.", dns.TypeA)
	if _, err := client.Exchange(ctx, req2); err != nil {
		t.Fatalf("second Exchange() error = %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("DoT server calls = %d, want 2", calls.Load())
	}
}

func TestDoTClientRejectsWrongCertificate(t *testing.T) {
	cert, roots := makeTestCertificate(t, []string{"other.kalyx.test"}, []net.IP{net.ParseIP("127.0.0.1")})
	_, port := startLocalDoT(t, cert, aHandler("203.0.113.1", 60, nil))
	cfg := config.ServerConfig{
		Name:      "Wrong Cert DoT",
		Protocol:  config.ProtocolDoT,
		Address:   "dot.kalyx.test:" + port,
		Bootstrap: []string{"127.0.0.1"},
	}
	client, err := NewClientWithOptions(cfg, ClientOptions{RootCAs: roots})
	if err != nil {
		t.Fatalf("NewClientWithOptions() error = %v", err)
	}
	req := new(dns.Msg)
	req.SetQuestion("wrongcert.test.", dns.TypeA)
	_, err = client.Exchange(context.Background(), req)
	if err == nil {
		t.Fatal("Exchange() succeeded with a certificate for another hostname")
	}
	if !strings.Contains(err.Error(), "DoT") {
		t.Errorf("error = %v, want DoT context", err)
	}
}

func TestDoTClientRequiresBootstrapForHostname(t *testing.T) {
	cfg := config.ServerConfig{Name: "No bootstrap", Protocol: config.ProtocolDoT, Address: "dot.example.com:853"}
	if _, err := NewClient(cfg); err == nil || !strings.Contains(err.Error(), "bootstrap") {
		t.Errorf("error = %v, want bootstrap requirement", err)
	}
	cfg.Address = "9.9.9.9"
	if client, err := NewClient(cfg); err != nil {
		t.Errorf("IP DoT endpoint without bootstrap rejected: %v", err)
	} else {
		dot := client.(*dotClient)
		if len(dot.targets) != 1 || dot.targets[0] != "9.9.9.9:853" {
			t.Errorf("targets = %v", dot.targets)
		}
	}
}
