// Package upstream implements loop-free DoH, DoT and UDP DNS clients and a
// health-aware, EWMA-scored server pool with hedged failover.
package upstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AxonFlix/KalyxDNS/internal/config"
	"github.com/miekg/dns"
)

const (
	maxDNSMessage = 65535
	dialTimeout   = 4 * time.Second
)

// Client sends one DNS query to one upstream server.
type Client interface {
	Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error)
}

type idleCloser interface {
	CloseIdleConnections()
}

// ClientOptions lets tests inject trust roots. Production code uses NewClient
// with the system trust store and full certificate verification.
type ClientOptions struct {
	RootCAs            *x509.CertPool
	InsecureSkipVerify bool // test-only escape hatch; never set by the app
}

// NewClient constructs the client for cfg.Protocol using the system roots.
func NewClient(cfg config.ServerConfig) (Client, error) {
	return NewClientWithOptions(cfg, ClientOptions{})
}

// NewClientWithOptions constructs a client with optional test trust settings.
func NewClientWithOptions(cfg config.ServerConfig, opts ClientOptions) (Client, error) {
	switch cfg.Protocol {
	case config.ProtocolDoH:
		return newDoHClient(cfg, opts)
	case config.ProtocolDoT:
		return newDoTClient(cfg, opts)
	case config.ProtocolUDP:
		return newUDPClient(cfg)
	default:
		return nil, fmt.Errorf("desteklenmeyen protokol: %q", cfg.Protocol)
	}
}

func closeIdle(c Client) {
	if c == nil {
		return
	}
	if ic, ok := c.(idleCloser); ok {
		ic.CloseIdleConnections()
	}
}

// endpointTargets returns the IP:port endpoints to dial for an upstream whose
// logical host is host. For hostnames the bootstrap list is mandatory, which
// guarantees that resolution never falls back to the local KalyxDNS listener.
func endpointTargets(host, port string, bootstrap []string) ([]string, error) {
	host = strings.Trim(host, "[]")
	// An IP literal is already a direct target. Any bootstrap list (for
	// example left over from switching protocols in the UI) is ignored so the
	// server really connects to the address the user configured.
	if ip := net.ParseIP(host); ip != nil {
		return []string{net.JoinHostPort(ip.String(), port)}, nil
	}
	if len(bootstrap) == 0 {
		return nil, fmt.Errorf("%q için bootstrap IP gerekli", host)
	}
	targets := make([]string, 0, len(bootstrap))
	for _, ip := range bootstrap {
		parsed := net.ParseIP(strings.Trim(strings.TrimSpace(ip), "[]"))
		if parsed == nil {
			return nil, fmt.Errorf("geçersiz bootstrap IP: %q", ip)
		}
		targets = append(targets, net.JoinHostPort(parsed.String(), port))
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("bağlanılacak hedef yok")
	}
	return targets, nil
}

func parseDoHURL(endpoint string) (host, port string, err error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", "", fmt.Errorf("DoH adresi: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return "", "", fmt.Errorf("DoH adresi https://host/yol biçiminde olmalı")
	}
	host = u.Hostname()
	port = u.Port()
	if port == "" {
		port = "443"
	}
	if n, convErr := strconv.Atoi(port); convErr != nil || n < 1 || n > 65535 {
		return "", "", fmt.Errorf("geçersiz DoH portu %q", port)
	}
	return host, port, nil
}

func splitEndpoint(address, defaultPort string) (host, port string, err error) {
	host, port, err = config.SplitHostPortDefault(address, defaultPort)
	if err != nil {
		return "", "", err
	}
	return strings.Trim(host, "[]"), port, nil
}

func tlsConfigFor(host string, opts ClientOptions) *tls.Config {
	return &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		RootCAs:            opts.RootCAs,
		InsecureSkipVerify: opts.InsecureSkipVerify, //nolint:gosec // explicitly test-only
	}
}

func contextDeadline(ctx context.Context, fallback time.Duration) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(fallback)
}

// attemptContext reserves a fair slice of the remaining parent deadline for one
// bootstrap target. Without it a blackholed first target would consume the whole
// query timeout and the working fallback target would never be tried.
func attemptContext(parent context.Context, attemptsLeft int) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if attemptsLeft <= 1 {
		return context.WithCancel(parent)
	}
	if deadline, ok := parent.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			return context.WithTimeout(parent, remaining/time.Duration(attemptsLeft))
		}
	}
	return context.WithCancel(parent)
}

func validateResponse(req, resp *dns.Msg) error {
	if resp == nil {
		return fmt.Errorf("boş DNS yanıtı")
	}
	if !resp.Response {
		return fmt.Errorf("upstream yanıtı QR=0")
	}
	if req != nil && resp.Id != req.Id {
		return fmt.Errorf("yanıt kimliği uyuşmuyor (istek %d, yanıt %d)", req.Id, resp.Id)
	}
	return nil
}

func prepareQuestion(req *dns.Msg) (*dns.Msg, []byte, error) {
	if req == nil {
		return nil, nil, fmt.Errorf("boş DNS isteği")
	}
	out := req.Copy()
	if out.Id == 0 {
		out.Id = dns.Id()
	}
	wire, err := out.Pack()
	if err != nil {
		return nil, nil, fmt.Errorf("DNS isteği paketlenemedi: %w", err)
	}
	return out, wire, nil
}

// readDNSFrame reads a two-byte length-prefixed DNS message from a stream.
func readDNSFrame(conn net.Conn) ([]byte, error) {
	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return nil, err
	}
	length := int(lenBuf[0])<<8 | int(lenBuf[1])
	if length < 12 {
		return nil, fmt.Errorf("geçersiz DNS çerçeve uzunluğu: %d", length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeDNSFrame(conn net.Conn, wire []byte) error {
	if len(wire) > maxDNSMessage {
		return fmt.Errorf("DNS mesajı çok büyük: %d bayt", len(wire))
	}
	frame := make([]byte, 2+len(wire))
	frame[0] = byte(len(wire) >> 8)
	frame[1] = byte(len(wire))
	copy(frame[2:], wire)
	_, err := conn.Write(frame)
	return err
}
