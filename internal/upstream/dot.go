package upstream

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

// dotClient implements DNS-over-TLS (RFC 7858) with two-byte TCP framing. It
// dials bootstrap IPs directly and uses the configured hostname for SNI and
// certificate verification, keeping name resolution fully loop-free.
type dotClient struct {
	host      string
	port      string
	targets   []string
	tlsConfig *tls.Config
}

func newDoTClient(cfg config.ServerConfig, opts ClientOptions) (*dotClient, error) {
	host, port, err := splitEndpoint(cfg.Address, "853")
	if err != nil {
		return nil, err
	}
	targets, err := endpointTargets(host, port, cfg.Bootstrap)
	if err != nil {
		return nil, fmt.Errorf("DoT %q: %w", cfg.Name, err)
	}
	return &dotClient{
		host:      host,
		port:      port,
		targets:   targets,
		tlsConfig: tlsConfigFor(host, opts),
	}, nil
}

func (c *dotClient) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out, wire, err := prepareQuestion(req)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for i, target := range c.targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attemptCtx, cancel := attemptContext(ctx, len(c.targets)-i)
		msg, exchangeErr := c.exchangeTarget(attemptCtx, target, out, wire)
		cancel()
		if exchangeErr == nil {
			return msg, nil
		}
		lastErr = exchangeErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("bağlanılacak hedef yok")
	}
	return nil, fmt.Errorf("DoT (%s): %w", c.host, lastErr)
}

func (c *dotClient) exchangeTarget(ctx context.Context, target string, out *dns.Msg, wire []byte) (*dns.Msg, error) {
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, fmt.Errorf("TCP bağlantısı (%s): %w", target, err)
	}
	conn := tls.Client(raw, c.tlsConfig)
	defer conn.Close()
	if err := conn.SetDeadline(contextDeadline(ctx, 6*time.Second)); err != nil {
		return nil, err
	}
	// Interrupt blocking handshake/read/write immediately on cancellation or
	// hedging so losing attempts never linger for the full deadline.
	stop := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stop()
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, fmt.Errorf("TLS el sıkışması (%s): %w", target, err)
	}
	if err := writeDNSFrame(conn, wire); err != nil {
		return nil, fmt.Errorf("DoT yazma: %w", err)
	}
	data, err := readDNSFrame(conn)
	if err != nil {
		return nil, fmt.Errorf("DoT okuma: %w", err)
	}
	if len(data) > maxDNSMessage {
		return nil, fmt.Errorf("DoT yanıtı çok büyük")
	}
	msg := new(dns.Msg)
	if err := msg.Unpack(data); err != nil {
		return nil, fmt.Errorf("DoT yanıtı ayrıştırılamadı: %w", err)
	}
	if err := validateResponse(out, msg); err != nil {
		return nil, fmt.Errorf("DoT: %w", err)
	}
	return msg, nil
}
