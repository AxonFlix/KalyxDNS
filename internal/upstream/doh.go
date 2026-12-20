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

type dohRoute struct {
	target    string
	transport *http.Transport
	client    *http.Client
}

// dohClient performs DNS-over-HTTPS (RFC 8484) using POST requests. It dials
// only pre-configured bootstrap IPs, so the resolver's own hostnames never need
// system DNS and can never loop back into the local listener. Each bootstrap
// target has its own HTTP transport so a stalled target cannot prevent the
// remaining bootstrap targets from being tried within the query deadline.
type dohClient struct {
	endpoint string
	host     string
	port     string
	targets  []string
	routes   []dohRoute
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
	routes := make([]dohRoute, 0, len(targets))
	for _, target := range targets {
		target := target
		dialer := &net.Dialer{KeepAlive: 30 * time.Second}
		transport := &http.Transport{
			Proxy: nil, // never route DoH through an environment proxy
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				conn, dialErr := dialer.DialContext(ctx, "tcp", target)
				if dialErr != nil {
					return nil, fmt.Errorf("DoH TCP bağlantısı (%s): %w", target, dialErr)
				}
				return conn, nil
			},
			ForceAttemptHTTP2:     true,
			TLSClientConfig:       tlsConfigFor(host, opts),
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			HTTP2: &http.HTTP2Config{
				SendPingTimeout: 30 * time.Second,
				PingTimeout:     15 * time.Second,
			},
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   8,
			MaxConnsPerHost:       16,
			IdleConnTimeout:       90 * time.Second,
			ExpectContinueTimeout: time.Second,
			DisableCompression:    true,
		}
		routes = append(routes, dohRoute{
			target:    target,
			transport: transport,
			client:    &http.Client{Transport: transport},
		})
	}
	return &dohClient{
		endpoint: cfg.Address,
		host:     host,
		port:     port,
		targets:  targets,
		routes:   routes,
	}, nil
}

func (c *dohClient) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out, wire, err := prepareQuestion(req)
	if err != nil {
		return nil, err
	}
	if len(c.routes) == 0 {
		return nil, fmt.Errorf("DoH (%s): bağlanılacak hedef yok", c.host)
	}
	var lastErr error
	for i, route := range c.routes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attemptCtx, cancel := attemptContext(ctx, len(c.routes)-i)
		msg, exchangeErr := c.exchangeRoute(attemptCtx, route, out, wire)
		cancel()
		if exchangeErr == nil {
			return msg, nil
		}
		lastErr = exchangeErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("bağlanılacak hedef yok")
	}
	return nil, fmt.Errorf("DoH (%s): %w", c.host, lastErr)
}

func (c *dohClient) exchangeRoute(ctx context.Context, route dohRoute, out *dns.Msg, wire []byte) (*dns.Msg, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(wire))
	if err != nil {
		return nil, fmt.Errorf("DoH isteği oluşturulamadı: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/dns-message")
	httpReq.Header.Set("Accept", "application/dns-message")
	httpReq.Header.Set("User-Agent", "KalyxDNS/1.1.0")
	httpReq.ContentLength = int64(len(wire))

	httpResp, err := route.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("DoH isteği (%s, %s): %w", c.host, route.target, err)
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

// CloseIdleConnections releases pooled HTTP/2 connections for every bootstrap
// target.
func (c *dohClient) CloseIdleConnections() {
	for _, route := range c.routes {
		if route.transport != nil {
			route.transport.CloseIdleConnections()
		}
	}
}
