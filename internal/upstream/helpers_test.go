package upstream

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// startLocalDNS starts a UDP+TCP DNS server on the same loopback port and
// registers cleanup with the test.
func startLocalDNS(t *testing.T, handler dns.Handler) (addr, port string) {
	t.Helper()
	var lastErr error
	for attempt := 0; attempt < 20; attempt++ {
		tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			lastErr = err
			continue
		}
		portNum := tcpLn.Addr().(*net.TCPAddr).Port
		udpConn, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", portNum))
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
				t.Fatalf("local DNS server did not start")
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
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(portNum)), strconv.Itoa(portNum)
	}
	t.Fatalf("could not start local DNS server: %v", lastErr)
	return "", ""
}

// startLocalDoT starts a DNS-over-TLS server on loopback and registers cleanup.
func startLocalDoT(t *testing.T, cert tls.Certificate, handler dns.Handler) (addr, port string) {
	t.Helper()
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen TCP: %v", err)
	}
	portNum := tcpLn.Addr().(*net.TCPAddr).Port
	tlsLn := tls.NewListener(tcpLn, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"dot"},
	})
	started := make(chan struct{}, 1)
	srv := &dns.Server{
		Listener:          tlsLn,
		Net:               "tcp-tls",
		Handler:           handler,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		NotifyStartedFunc: func() { started <- struct{}{} },
	}
	go func() { _ = srv.ActivateAndServe() }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatalf("local DoT server did not start")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.ShutdownContext(ctx)
	})
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(portNum)), strconv.Itoa(portNum)
}

func makeTestCertificate(t *testing.T, dnsNames []string, ips []net.IP) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		t.Fatalf("serial: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "KalyxDNS Test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func aReply(q *dns.Msg, ip string, ttl uint32) *dns.Msg {
	resp := new(dns.Msg)
	resp.SetReply(q)
	resp.RecursionAvailable = true
	if len(q.Question) == 1 {
		rr, err := dns.NewRR(fmt.Sprintf("%s %d IN A %s", q.Question[0].Name, ttl, ip))
		if err == nil {
			resp.Answer = append(resp.Answer, rr)
		}
	}
	return resp
}

func aHandler(ip string, ttl uint32, calls *atomicInt64) dns.HandlerFunc {
	return func(w dns.ResponseWriter, r *dns.Msg) {
		if calls != nil {
			calls.Add(1)
		}
		_ = w.WriteMsg(aReply(r, ip, ttl))
	}
}

type atomicInt64 struct {
	mu sync.Mutex
	n  int64
}

func (a *atomicInt64) Add(delta int64) {
	a.mu.Lock()
	a.n += delta
	a.mu.Unlock()
}

func (a *atomicInt64) Load() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.n
}
