package upstream

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

func TestUDPClientAnswerAndBootstrap(t *testing.T) {
	calls := &atomicInt64{}
	addr, port := startLocalDNS(t, aHandler("203.0.113.54", 60, calls))

	cfg := config.ServerConfig{ID: "udp-local", Name: "Local UDP", Protocol: config.ProtocolUDP, Address: addr, Enabled: true}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	req := new(dns.Msg)
	req.SetQuestion("udp.example.test.", dns.TypeA)
	req.Id = 777
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := client.Exchange(ctx, req)
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if resp.Id != 777 || len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "203.0.113.54" {
		t.Errorf("unexpected response: id=%d answers=%+v", resp.Id, resp.Answer)
	}

	// A hostname endpoint with a bootstrap IP resolves through the bootstrap
	// address and never touches system DNS.
	hostCfg := config.ServerConfig{
		Name:      "Local UDP hostname",
		Protocol:  config.ProtocolUDP,
		Address:   "dns.kalyx.test:" + port,
		Bootstrap: []string{"127.0.0.1"},
	}
	hostClient, err := NewClient(hostCfg)
	if err != nil {
		t.Fatalf("NewClient(hostname) error = %v", err)
	}
	udp, ok := hostClient.(*udpClient)
	if !ok {
		t.Fatalf("client type = %T, want *udpClient", hostClient)
	}
	if len(udp.targets) != 1 || udp.targets[0] != net.JoinHostPort("127.0.0.1", port) {
		t.Errorf("targets = %v, want 127.0.0.1:%s", udp.targets, port)
	}
	req2 := new(dns.Msg)
	req2.SetQuestion("bootstrap.example.test.", dns.TypeA)
	resp2, err := hostClient.Exchange(ctx, req2)
	if err != nil {
		t.Fatalf("hostname Exchange() error = %v", err)
	}
	if len(resp2.Answer) != 1 {
		t.Errorf("unexpected hostname answer: %+v", resp2.Answer)
	}
	if calls.Load() != 2 {
		t.Errorf("server calls = %d, want 2", calls.Load())
	}

	noBootstrap := config.ServerConfig{Name: "x", Protocol: config.ProtocolUDP, Address: "dns.example.com:53"}
	if _, err := NewClient(noBootstrap); err == nil || !strings.Contains(err.Error(), "bootstrap") {
		t.Errorf("error = %v, want bootstrap requirement", err)
	}
}

func TestUDPClientTCPFallbackOnTruncation(t *testing.T) {
	var udpCalls, tcpCalls atomicInt64
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		if strings.HasPrefix(w.LocalAddr().Network(), "udp") {
			udpCalls.Add(1)
			resp := new(dns.Msg)
			resp.SetReply(r)
			resp.Truncated = true
			resp.RecursionAvailable = true
			_ = w.WriteMsg(resp)
			return
		}
		tcpCalls.Add(1)
		_ = w.WriteMsg(aReply(r, "203.0.113.55", 60))
	})
	addr, _ := startLocalDNS(t, handler)
	cfg := config.ServerConfig{Name: "Truncating UDP", Protocol: config.ProtocolUDP, Address: addr}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	req := new(dns.Msg)
	req.SetQuestion("truncated.example.test.", dns.TypeA)
	resp, err := client.Exchange(context.Background(), req)
	if err != nil {
		t.Fatalf("Exchange() error = %v", err)
	}
	if resp.Truncated {
		t.Error("response is still truncated after TCP fallback")
	}
	if len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "203.0.113.55" {
		t.Errorf("unexpected TCP fallback answer: %+v", resp.Answer)
	}
	if udpCalls.Load() != 1 || tcpCalls.Load() != 1 {
		t.Errorf("udp calls=%d tcp calls=%d, want 1 each", udpCalls.Load(), tcpCalls.Load())
	}
}

func TestEndpointTargetsPreferIPLiteral(t *testing.T) {
	targets, err := endpointTargets("9.9.9.9", "53", []string{"1.1.1.1", "1.0.0.1"})
	if err != nil {
		t.Fatalf("endpointTargets(IP) error = %v", err)
	}
	if len(targets) != 1 || targets[0] != "9.9.9.9:53" {
		t.Errorf("IP literal targets = %v, want [9.9.9.9:53] (bootstrap must be ignored)", targets)
	}
	targets, err = endpointTargets("dns.example.test", "853", []string{"1.1.1.1", "1.0.0.1"})
	if err != nil {
		t.Fatalf("endpointTargets(hostname) error = %v", err)
	}
	if len(targets) != 2 || targets[0] != "1.1.1.1:853" || targets[1] != "1.0.0.1:853" {
		t.Errorf("hostname targets = %v", targets)
	}
	if _, err := endpointTargets("dns.example.test", "853", nil); err == nil {
		t.Error("hostname without bootstrap accepted")
	}
	if _, err := endpointTargets("dns.example.test", "853", []string{"not-an-ip"}); err == nil {
		t.Error("invalid bootstrap accepted")
	}
}

func TestUDPClientTimeout(t *testing.T) {
	// Reserve a loopback port and close it so the port is very likely unused.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	cfg := config.ServerConfig{Name: "Unreachable", Protocol: config.ProtocolUDP, Address: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	req := new(dns.Msg)
	req.SetQuestion("timeout.test.", dns.TypeA)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = client.Exchange(ctx, req)
	if err == nil {
		t.Fatal("Exchange() to an unused port succeeded")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Exchange() took %v for a 150ms context", elapsed)
	}
}
