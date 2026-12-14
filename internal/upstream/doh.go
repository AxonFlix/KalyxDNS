package upstream

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

// dohClient performs DNS-over-HTTPS (RFC 8484) using POST requests. Its
// http.Transport is wired to dial only pre-configured bootstrap IPs, so the
// resolver's own hostnames never need system DNS and can never loop back into
// the local listener. Connections are pooled and HTTP/2 is negotiated via ALPN.
type dohClient struct {
	endpoint  string
	host      string
	port      string
	targets   []string
	transport *http.Transport
	client    *http.Client
}

func newDoHClient(cfg config.ServerConfig, opts ClientOptions) (*dohClient, error) {
	host, port, err := parseDoHURL(cfg.Address)
	if err != nil {
		return nil, err
	}
	targets, err := endpointTargets(host, port, cfg.Bootstrap)
	if err != nil {
		return nil, fmt.Errorf("DoH %q: %w", cfg.Name, err)
	}
	tlsCfg := tlsConfigFor(host, opts)
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	targetList := strings.Join(targets, ", ")
	dialContext := func(ctx context.Context, network, _ string) (net.Conn, error) {
		var lastErr error
		for _, target := range targets {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			attemptCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			conn, dialErr := dialer.DialContext(attemptCtx, "tcp", target)
			cancel()
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("hedef yok")
		}
		return nil, fmt.Errorf("DoH TCP bağlantısı (%s): %w", targetList, lastErr)
	}
	transport := &http.Transport{
		Proxy:                 nil, // never route DoH through an environment proxy
		DialContext:           dialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   5 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		MaxConnsPerHost:       16,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
	return &dohClient{
		endpoint:  cfg.Address,
		host:      host,
		port:      port,
		targets:   targets,
		transport: transport,
		client:    &http.Client{Transport: transport},
	}, nil
}

func (c *dohClient) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	out, wire, err := prepareQuestion(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(wire))
	if err != nil {
		return nil, fmt.Errorf("DoH isteği oluşturulamadı: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/dns-message")
	httpReq.Header.Set("Accept", "application/dns-message")
	httpReq.Header.Set("User-Agent", "KalyxDNS/1.0")
	httpReq.ContentLength = int64(len(wire))

	httpResp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("DoH isteği (%s): %w", c.host, err)
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(httpResp.Body, maxDNSMessage+1))
	if err != nil {
		return nil, fmt.Errorf("DoH yanıtı okunamadı: %w", err)
	}
	if httpResp.StatusCode != http.StatusOK {
		detail := strings.TrimSpace(string(body))
		if len(detail) > 160 {
			detail = detail[:160] + "…"
		}
		if detail == "" {
			detail = httpResp.Status
		}
		return nil, fmt.Errorf("DoH HTTP %d: %s", httpResp.StatusCode, detail)
	}
	if len(body) > maxDNSMessage {
		return nil, fmt.Errorf("DoH yanıtı çok büyük (%d bayt)", len(body))
	}
	if len(body) < 12 {
		return nil, fmt.Errorf("DoH yanıtı çok kısa (%d bayt)", len(body))
	}
	msg := new(dns.Msg)
	if err := msg.Unpack(body); err != nil {
		return nil, fmt.Errorf("DoH yanıtı ayrıştırılamadı: %w", err)
	}
	if err := validateResponse(out, msg); err != nil {
		return nil, fmt.Errorf("DoH: %w", err)
	}
	return msg, nil
}

// CloseIdleConnections releases pooled HTTP/2 connections.
func (c *dohClient) CloseIdleConnections() {
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}
