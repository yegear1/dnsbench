package probe

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/ye-sandbox/dnsbench/internal/config"
)

func TestProbeHTTP_HTTPSAndTimings(t *testing.T) {
	cert, pool := generateSelfSignedCert(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead && r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	defer srv.Close()

	// Replace 127.0.0.1 with localhost so DNS resolution goes through our mock DNS server.
	targetURL := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	dnsAddr := startMockGeoDNSServer(t, "127.0.0.1", "", dns.RcodeSuccess)

	prober := NewProber(Options{
		Timeout:   2 * time.Second,
		TLSConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12},
	})
	defer prober.Close()

	res := config.Resolver{
		Name:      "local-udp",
		Address:   dnsAddr,
		Protocols: []config.Protocol{config.ProtocolUDP},
	}

	s := prober.ProbeHTTP(context.Background(), res, config.ProtocolUDP, targetURL)
	if s.Error != "" {
		t.Fatalf("unexpected error: %s", s.Error)
	}
	if s.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", s.StatusCode)
	}
	if s.Domain != "localhost" || s.ResolvedIP != "127.0.0.1" {
		t.Fatalf("unexpected domain/ip: domain=%q ip=%q", s.Domain, s.ResolvedIP)
	}
	if s.DNSMs <= 0 || s.TCPMs <= 0 || s.TLSMs <= 0 || s.TTFBMs <= 0 || s.TotalMs <= 0 {
		t.Fatalf("expected positive timings, got dns=%v tcp=%v tls=%v ttfb=%v total=%v",
			s.DNSMs, s.TCPMs, s.TLSMs, s.TTFBMs, s.TotalMs)
	}
	if s.TotalMs < s.DNSMs || s.TotalMs < s.TTFBMs {
		t.Fatalf("expected total_ms >= dns_ms and ttfb_ms, got total=%v dns=%v ttfb=%v",
			s.TotalMs, s.DNSMs, s.TTFBMs)
	}
}

func TestProbeHTTP_HEADFallbackToGET(t *testing.T) {
	cert, pool := generateSelfSignedCert(t)
	var methods []string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	defer srv.Close()

	targetURL := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	dnsAddr := startMockGeoDNSServer(t, "127.0.0.1", "", dns.RcodeSuccess)

	prober := NewProber(Options{
		Timeout:   2 * time.Second,
		TLSConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12},
	})
	defer prober.Close()

	res := config.Resolver{
		Name:      "local-udp",
		Address:   dnsAddr,
		Protocols: []config.Protocol{config.ProtocolUDP},
	}

	s := prober.ProbeHTTP(context.Background(), res, config.ProtocolUDP, targetURL)
	if s.Error != "" {
		t.Fatalf("unexpected error: %s", s.Error)
	}
	if s.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 after GET fallback, got %d", s.StatusCode)
	}
	if len(methods) != 2 || methods[0] != http.MethodHead || methods[1] != http.MethodGet {
		t.Fatalf("expected [HEAD GET], got %v", methods)
	}
}

func TestProbeHTTP_ErrorsAndCycle(t *testing.T) {
	nxAddr := startMockGeoDNSServer(t, "", "", dns.RcodeNameError)
	prober := NewProber(Options{Timeout: 500 * time.Millisecond, StaggerSpacing: 0})
	defer prober.Close()

	resNX := config.Resolver{Name: "nx", Address: nxAddr, Protocols: []config.Protocol{config.ProtocolUDP}}
	s := prober.ProbeHTTP(context.Background(), resNX, config.ProtocolUDP, "https://missing.example/")
	if s.Error == "" || s.StatusCode != 0 || s.ResolvedIP != "" {
		t.Fatalf("expected DNS error sample, got %+v", s)
	}

	bad := prober.ProbeHTTP(context.Background(), resNX, config.ProtocolUDP, "ftp://example.com")
	if !strings.Contains(bad.Error, "unsupported url scheme") {
		t.Fatalf("expected scheme error, got %+v", bad)
	}

	samples, err := prober.RunHTTPCycle(context.Background(), []config.Resolver{resNX}, []string{"https://missing.example/"})
	if err != nil {
		t.Fatalf("RunHTTPCycle failed: %v", err)
	}
	if len(samples) != 1 || samples[0].Error == "" {
		t.Fatalf("expected 1 error sample from RunHTTPCycle, got %+v", samples)
	}
}
