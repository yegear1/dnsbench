package probe

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/ye-sandbox/dnsbench/internal/config"
)

func startMockGeoDNSServer(t *testing.T, ipv4 string, ipv6 string, rcode int) string {
	t.Helper()
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(r)
		resp.Rcode = rcode
		if rcode == dns.RcodeSuccess && len(r.Question) > 0 {
			q := r.Question[0]
			switch q.Qtype {
			case dns.TypeA:
				if ipv4 != "" {
					resp.Answer = append(resp.Answer, &dns.A{
						Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
						A:   net.ParseIP(ipv4),
					})
					// Duplicate A record to verify deduplication.
					resp.Answer = append(resp.Answer, &dns.A{
						Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
						A:   net.ParseIP(ipv4),
					})
				}
			case dns.TypeAAAA:
				if ipv6 != "" {
					resp.Answer = append(resp.Answer, &dns.AAAA{
						Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 60},
						AAAA: net.ParseIP(ipv6),
					})
				}
			}
		}
		_ = w.WriteMsg(resp)
	})
	return startUDPServer(t, handler)
}

func startLocalTLSListener(t *testing.T, cert tls.Certificate) int {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if tc, ok := c.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}

func startLocalTCPListener(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("tcp listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}

func TestProbeGeoDNS_TCPAndTLS(t *testing.T) {
	cert, pool := generateSelfSignedCert(t)
	port := startLocalTLSListener(t, cert)
	dnsAddr := startMockGeoDNSServer(t, "127.0.0.1", "", dns.RcodeSuccess)

	prober := NewProber(Options{
		Timeout: 2 * time.Second,
	})
	defer prober.Close()

	res := config.Resolver{
		Name:      "local-udp",
		Address:   dnsAddr,
		Protocols: []config.Protocol{config.ProtocolUDP},
	}

	samples := prober.ProbeGeoDNS(context.Background(), res, config.ProtocolUDP, "localhost", GeoDNSOptions{
		Port:      port,
		UseTLS:    true,
		TLSConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12},
	})

	if len(samples) != 1 {
		t.Fatalf("expected 1 deduplicated sample, got %d: %+v", len(samples), samples)
	}
	s := samples[0]
	if s.Error != "" {
		t.Fatalf("unexpected error: %s", s.Error)
	}
	if s.ResolvedIP != "127.0.0.1" || s.IPFamily != "A" || s.Port != port {
		t.Fatalf("unexpected sample metadata: %+v", s)
	}
	if s.TCPRTTMs < 0 || s.TLSRTTMs < 0 || s.TotalRTTMs < s.TCPRTTMs {
		t.Fatalf("unexpected RTT values: tcp=%v tls=%v total=%v", s.TCPRTTMs, s.TLSRTTMs, s.TotalRTTMs)
	}
}

func TestProbeGeoDNS_TCPOnly(t *testing.T) {
	port := startLocalTCPListener(t)
	dnsAddr := startMockGeoDNSServer(t, "127.0.0.1", "", dns.RcodeSuccess)

	prober := NewProber(Options{Timeout: 2 * time.Second})
	defer prober.Close()

	res := config.Resolver{
		Name:      "local-udp",
		Address:   dnsAddr,
		Protocols: []config.Protocol{config.ProtocolUDP},
	}

	samples := prober.ProbeGeoDNS(context.Background(), res, config.ProtocolUDP, "gaming.example", GeoDNSOptions{
		Port:   port,
		UseTLS: false,
	})

	if len(samples) != 1 {
		t.Fatalf("expected 1 sample, got %d", len(samples))
	}
	s := samples[0]
	if s.Error != "" {
		t.Fatalf("unexpected error: %s", s.Error)
	}
	if s.TLSRTTMs != 0 || s.TotalRTTMs != s.TCPRTTMs {
		t.Fatalf("expected TCP-only RTT, got tls=%v total=%v tcp=%v", s.TLSRTTMs, s.TotalRTTMs, s.TCPRTTMs)
	}
}

func TestProbeGeoDNS_NXDOMAINAndDialError(t *testing.T) {
	nxAddr := startMockGeoDNSServer(t, "", "", dns.RcodeNameError)
	prober := NewProber(Options{Timeout: 500 * time.Millisecond})
	defer prober.Close()

	resNX := config.Resolver{Name: "nx", Address: nxAddr, Protocols: []config.Protocol{config.ProtocolUDP}}
	nxSamples := prober.ProbeGeoDNS(context.Background(), resNX, config.ProtocolUDP, "missing.example", DefaultGeoDNSOptions())
	if len(nxSamples) != 1 || nxSamples[0].Error == "" || nxSamples[0].ResolvedIP != "" {
		t.Fatalf("expected 1 error sample for NXDOMAIN, got %+v", nxSamples)
	}

	// Closed port dial error: allocate an ephemeral port and close it immediately.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	okAddr := startMockGeoDNSServer(t, "127.0.0.1", "", dns.RcodeSuccess)
	resOK := config.Resolver{Name: "ok", Address: okAddr, Protocols: []config.Protocol{config.ProtocolUDP}}
	errSamples := prober.ProbeGeoDNS(context.Background(), resOK, config.ProtocolUDP, "gaming.example", GeoDNSOptions{
		Port:   closedPort,
		UseTLS: false,
	})
	if len(errSamples) != 1 {
		t.Fatalf("expected 1 dial error sample, got %d", len(errSamples))
	}
	if !strings.Contains(errSamples[0].Error, "tcp dial") || errSamples[0].ResolvedIP != "127.0.0.1" {
		t.Fatalf("unexpected dial error sample: %+v", errSamples[0])
	}
}

func TestRunGeoDNSCycle_FiltersGamingDomains(t *testing.T) {
	port := startLocalTCPListener(t)
	dnsAddr := startMockGeoDNSServer(t, "127.0.0.1", "", dns.RcodeSuccess)

	prober := NewProber(Options{Timeout: 2 * time.Second, StaggerSpacing: 0})
	defer prober.Close()

	resolvers := []config.Resolver{
		{Name: "r1", Address: dnsAddr, Protocols: []config.Protocol{config.ProtocolUDP, config.ProtocolTCP}},
	}
	domains := []config.TargetDomain{
		{Domain: "cloudflare.com", Profile: config.ProfileCached},
		{Domain: "example.com", Profile: config.ProfileUncached},
		{Domain: "steampowered.com", Profile: config.ProfileGaming},
	}

	samples, err := prober.RunGeoDNSCycle(context.Background(), resolvers, domains, GeoDNSOptions{
		Port:   port,
		UseTLS: false,
	})
	if err != nil {
		t.Fatalf("RunGeoDNSCycle failed: %v", err)
	}
	if len(samples) != 1 {
		t.Fatalf("expected 1 sample (gaming domain only), got %d: %+v", len(samples), samples)
	}
	if samples[0].Domain != "steampowered.com" || samples[0].Error != "" {
		t.Fatalf("unexpected cycle sample: %+v", samples[0])
	}
}
