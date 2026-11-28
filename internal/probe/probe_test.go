package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/ye-sandbox/dnsbench/internal/config"
)

func generateSelfSignedCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	leaf, err := x509.ParseCertificate(derBytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(leaf)

	cert := tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  priv,
		Leaf:        leaf,
	}
	return cert, pool
}

func startMockDNSHandler(seen *[]string, mu *sync.Mutex) dns.HandlerFunc {
	return func(w dns.ResponseWriter, r *dns.Msg) {
		if len(r.Question) > 0 && seen != nil && mu != nil {
			mu.Lock()
			*seen = append(*seen, r.Question[0].Name)
			mu.Unlock()
		}
		resp := new(dns.Msg)
		resp.SetReply(r)
		if len(r.Question) > 0 {
			resp.Answer = append(resp.Answer, &dns.A{
				Hdr: dns.RR_Header{
					Name:   r.Question[0].Name,
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    60,
				},
				A: net.ParseIP("93.184.216.34"),
			})
		}
		_ = w.WriteMsg(resp)
	}
}

func startUDPServer(t *testing.T, handler dns.Handler) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: handler}
	go func() {
		_ = srv.ActivateAndServe()
	}()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func startTCPServer(t *testing.T, handler dns.Handler) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	srv := &dns.Server{Listener: ln, Handler: handler}
	go func() {
		_ = srv.ActivateAndServe()
	}()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return ln.Addr().String()
}

func startDoTServer(t *testing.T, cert tls.Certificate, handler dns.Handler) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("listen dot: %v", err)
	}
	srv := &dns.Server{Listener: ln, Handler: handler}
	go func() {
		_ = srv.ActivateAndServe()
	}()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return ln.Addr().String()
}

func startDoHServer(t *testing.T, cert tls.Certificate, handler dns.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req := new(dns.Msg)
		if err := req.Unpack(body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		rw := &dohResponseWriter{}
		handler(rw, req)
		wire, err := rw.msg.Pack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(wire)
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

type dohResponseWriter struct {
	msg *dns.Msg
}

func (d *dohResponseWriter) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443}
}
func (d *dohResponseWriter) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}
}
func (d *dohResponseWriter) WriteMsg(m *dns.Msg) error   { d.msg = m; return nil }
func (d *dohResponseWriter) Write(b []byte) (int, error) { return len(b), nil }
func (d *dohResponseWriter) Close() error                { return nil }
func (d *dohResponseWriter) TsigStatus() error           { return nil }
func (d *dohResponseWriter) TsigTimersOnly(bool)         {}
func (d *dohResponseWriter) Hijack()                     {}

func TestProbeProtocolsAndColdWarmTLS(t *testing.T) {
	cert, pool := generateSelfSignedCert(t)
	var mu sync.Mutex
	var seen []string
	handler := startMockDNSHandler(&seen, &mu)

	udpAddr := startUDPServer(t, handler)
	tcpAddr := startTCPServer(t, handler)
	dotAddr := startDoTServer(t, cert, handler)
	dohSrv := startDoHServer(t, cert, handler)

	prober := NewProber(Options{
		Timeout:        2 * time.Second,
		StaggerSpacing: 5 * time.Millisecond,
		TLSConfig: &tls.Config{
			RootCAs:    pool,
			ServerName: "localhost",
			MinVersion: tls.VersionTLS12,
		},
	})
	defer prober.Close()

	resolver := config.Resolver{
		Name:      "mock",
		Address:   udpAddr,
		DoTAddr:   dotAddr,
		DoTHost:   "localhost",
		DoHURL:    dohSrv.URL,
		Protocols: []config.Protocol{config.ProtocolUDP, config.ProtocolTCP, config.ProtocolDoT, config.ProtocolDoH},
	}
	tcpResolver := resolver
	tcpResolver.Address = tcpAddr

	ctx := context.Background()
	target := config.TargetDomain{Domain: "example.com", Profile: config.ProfileCached}

	// UDP
	sUDP := prober.ProbeOne(ctx, resolver, config.ProtocolUDP, target)
	if sUDP.Error != "" || sUDP.RCode != "NOERROR" || sUDP.ColdTLS {
		t.Fatalf("unexpected UDP sample: %+v", sUDP)
	}

	// TCP
	sTCP := prober.ProbeOne(ctx, tcpResolver, config.ProtocolTCP, target)
	if sTCP.Error != "" || sTCP.RCode != "NOERROR" || sTCP.ColdTLS {
		t.Fatalf("unexpected TCP sample: %+v", sTCP)
	}

	// DoT: first cold, second warm, after reset cold
	sDoT1 := prober.ProbeOne(ctx, resolver, config.ProtocolDoT, target)
	if sDoT1.Error != "" || sDoT1.RCode != "NOERROR" || !sDoT1.ColdTLS {
		t.Fatalf("expected cold DoT sample on first probe, got: %+v", sDoT1)
	}
	sDoT2 := prober.ProbeOne(ctx, resolver, config.ProtocolDoT, target)
	if sDoT2.Error != "" || sDoT2.RCode != "NOERROR" || sDoT2.ColdTLS {
		t.Fatalf("expected warm DoT sample on second probe, got: %+v", sDoT2)
	}

	// DoH: first cold, second warm
	sDoH1 := prober.ProbeOne(ctx, resolver, config.ProtocolDoH, target)
	if sDoH1.Error != "" || sDoH1.RCode != "NOERROR" || !sDoH1.ColdTLS {
		t.Fatalf("expected cold DoH sample on first probe, got: %+v", sDoH1)
	}
	sDoH2 := prober.ProbeOne(ctx, resolver, config.ProtocolDoH, target)
	if sDoH2.Error != "" || sDoH2.RCode != "NOERROR" || sDoH2.ColdTLS {
		t.Fatalf("expected warm DoH sample on second probe, got: %+v", sDoH2)
	}

	prober.ResetTLSState()
	sDoT3 := prober.ProbeOne(ctx, resolver, config.ProtocolDoT, target)
	if !sDoT3.ColdTLS {
		t.Fatalf("expected cold DoT sample after ResetTLSState, got: %+v", sDoT3)
	}
}

func TestUncachedProfileAndStaggeredCycle(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	handler := startMockDNSHandler(&seen, &mu)
	udpAddr := startUDPServer(t, handler)

	prober := NewProber(Options{
		Timeout:        time.Second,
		StaggerSpacing: 10 * time.Millisecond,
	})
	defer prober.Close()

	resolvers := []config.Resolver{
		{Name: "r1", Address: udpAddr, Protocols: []config.Protocol{config.ProtocolUDP}},
		{Name: "r2", Address: udpAddr, Protocols: []config.Protocol{config.ProtocolUDP}},
	}
	domains := []config.TargetDomain{
		{Domain: "example.com", Profile: config.ProfileUncached},
		{Domain: "cloudflare.com", Profile: config.ProfileCached},
	}

	start := time.Now()
	samples, err := prober.RunCycle(context.Background(), resolvers, domains)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunCycle failed: %v", err)
	}
	if len(samples) != 4 {
		t.Fatalf("expected 4 samples, got %d", len(samples))
	}
	// 4 tasks with 10ms stagger -> at least 3 * 10ms = 30ms.
	if elapsed < 25*time.Millisecond {
		t.Fatalf("expected staggered execution >= 25ms, took %v", elapsed)
	}

	mu.Lock()
	defer mu.Unlock()
	var uncachedQueries []string
	for _, q := range seen {
		if strings.HasSuffix(q, ".example.com.") && strings.HasPrefix(q, "bench-") {
			uncachedQueries = append(uncachedQueries, q)
		}
	}
	if len(uncachedQueries) != 2 {
		t.Fatalf("expected 2 randomized uncached queries, got %v", seen)
	}
	if uncachedQueries[0] == uncachedQueries[1] {
		t.Fatalf("expected distinct randomized uncached queries, got %v", uncachedQueries)
	}
}
