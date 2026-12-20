package upstream

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

// udpClient sends plain DNS over UDP and automatically retries truncated
// answers over TCP, as required by RFC 1035/7766.
type udpClient struct {
	host    string
	port    string
	targets []string
}

func newUDPClient(cfg config.ServerConfig) (*udpClient, error) {
	host, port, err := splitEndpoint(cfg.Address, "53")
	if err != nil {
		return nil, err
	}
	targets, err := endpointTargets(host, port, cfg.Bootstrap)
	if err != nil {
		return nil, fmt.Errorf("UDP %q: %w", cfg.Name, err)
	}
	return &udpClient{host: host, port: port, targets: targets}, nil
}

func (c *udpClient) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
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
		msg, exchangeErr := c.exchangeUDP(attemptCtx, target, out, wire)
		if exchangeErr == nil && msg.Truncated {
			msg, exchangeErr = c.exchangeTCP(attemptCtx, target, out, wire)
		}
		cancel()
		if exchangeErr == nil {
			return msg, nil
		}
		lastErr = exchangeErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("bağlanılacak hedef yok")
	}
	return nil, fmt.Errorf("UDP (%s): %w", c.host, lastErr)
}

func (c *udpClient) exchangeUDP(ctx context.Context, target string, out *dns.Msg, wire []byte) (*dns.Msg, error) {
	dialer := &net.Dialer{}
	conn, err := dialer.DialContext(ctx, "udp", target)
	if err != nil {
		return nil, fmt.Errorf("UDP bağlantısı (%s): %w", target, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(contextDeadline(ctx, 5*time.Second)); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if _, err := conn.Write(wire); err != nil {
		return nil, fmt.Errorf("UDP yazma (%s): %w", target, err)
	}
	buf := make([]byte, maxDNSMessage)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, fmt.Errorf("UDP okuma (%s): %w", target, err)
	}
	msg := new(dns.Msg)
	if err := msg.Unpack(buf[:n]); err != nil {
		return nil, fmt.Errorf("UDP yanıtı ayrıştırılamadı: %w", err)
	}
	if err := validateResponse(out, msg); err != nil {
		return nil, fmt.Errorf("UDP: %w", err)
	}
	return msg, nil
}

func (c *udpClient) exchangeTCP(ctx context.Context, target string, out *dns.Msg, wire []byte) (*dns.Msg, error) {
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, fmt.Errorf("TCP yedeği bağlantısı (%s): %w", target, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(contextDeadline(ctx, 5*time.Second)); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if err := writeDNSFrame(conn, wire); err != nil {
		return nil, fmt.Errorf("TCP yedeği yazma: %w", err)
	}
	data, err := readDNSFrame(conn)
	if err != nil {
		return nil, fmt.Errorf("TCP yedeği okuma: %w", err)
	}
	msg := new(dns.Msg)
	if err := msg.Unpack(data); err != nil {
		return nil, fmt.Errorf("TCP yedeği ayrıştırılamadı: %w", err)
	}
	if err := validateResponse(out, msg); err != nil {
		return nil, fmt.Errorf("UDP/TCP: %w", err)
	}
	return msg, nil
}
