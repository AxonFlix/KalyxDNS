package upstream

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

// TestLivePublicDoHServers performs opt-in real-network queries against a
// local list of public resolvers. KalyxDNS itself ships no preconfigured
// servers; this list exists only for this manual test. Ordinary unit test runs
// stay offline:
//
//	KALYXDNS_LIVE_TEST=1 go test -v ./internal/upstream -run TestLivePublicDoHServers
func TestLivePublicDoHServers(t *testing.T) {
	if os.Getenv("KALYXDNS_LIVE_TEST") == "" {
		t.Skip("set KALYXDNS_LIVE_TEST=1 to run real-network resolver tests")
	}
	testServers := []config.ServerConfig{
		{ID: "cloudflare", Name: "Cloudflare DoH", Protocol: config.ProtocolDoH, Address: "https://cloudflare-dns.com/dns-query", Bootstrap: []string{"1.1.1.1", "1.0.0.1"}, Enabled: true},
		{ID: "google", Name: "Google DoH", Protocol: config.ProtocolDoH, Address: "https://dns.google/dns-query", Bootstrap: []string{"8.8.8.8", "8.8.4.4"}, Enabled: true},
		{ID: "quad9", Name: "Quad9 DoH", Protocol: config.ProtocolDoH, Address: "https://dns.quad9.net/dns-query", Bootstrap: []string{"9.9.9.9", "149.112.112.112"}, Enabled: true},
		{ID: "adguard", Name: "AdGuard DoH", Protocol: config.ProtocolDoH, Address: "https://dns.adguard-dns.com/dns-query", Bootstrap: []string{"94.140.14.14", "94.140.15.15"}, Enabled: true},
	}
	var cloudflare Client
	for _, cfg := range testServers {
		cfg := cfg
		t.Run(cfg.ID, func(t *testing.T) {
			client, err := NewClient(cfg)
			if err != nil {
				t.Fatalf("NewClient(%s): %v", cfg.Name, err)
			}
			if cfg.ID == "cloudflare" {
				cloudflare = client
			}
			req := new(dns.Msg)
			req.SetQuestion("example.com.", dns.TypeA)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			start := time.Now()
			resp, err := client.Exchange(ctx, req)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("%s query failed after %v: %v", cfg.Name, elapsed, err)
			}
			if resp.Rcode != dns.RcodeSuccess {
				t.Fatalf("%s returned %s", cfg.Name, dns.RcodeToString[resp.Rcode])
			}
			if len(resp.Answer) == 0 {
				t.Fatalf("%s returned no answers", cfg.Name)
			}
			foundA := false
			for _, rr := range resp.Answer {
				if _, ok := rr.(*dns.A); ok {
					foundA = true
				}
			}
			if !foundA {
				t.Errorf("%s returned no A record: %+v", cfg.Name, resp.Answer)
			}
			t.Logf("%s answered example.com A in %v (%d answers)", cfg.Name, elapsed.Round(time.Millisecond), len(resp.Answer))
		})
	}

	if cloudflare == nil {
		return
	}
	t.Run("cloudflare-https-record", func(t *testing.T) {
		req := new(dns.Msg)
		req.SetQuestion("cloudflare.com.", dns.TypeHTTPS)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		resp, err := cloudflare.Exchange(ctx, req)
		if err != nil {
			t.Fatalf("HTTPS query failed: %v", err)
		}
		if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) == 0 {
			t.Fatalf("HTTPS query returned rcode=%s answers=%d", dns.RcodeToString[resp.Rcode], len(resp.Answer))
		}
		t.Logf("HTTPS record answer type: %s", dns.TypeToString[resp.Answer[0].Header().Rrtype])
	})
}
