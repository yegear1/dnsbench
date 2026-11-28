package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseResolvConfNameservers(t *testing.T) {
	input := `
# systemd-resolved stub
nameserver 127.0.0.53 ; local stub
nameserver 192.168.15.1
nameserver fe80::1%eth0
nameserver invalid-ip
search lan
`
	ips := ParseResolvConfNameservers(strings.NewReader(input))
	if len(ips) != 3 {
		t.Fatalf("expected 3 parsed IPs, got %d (%v)", len(ips), ips)
	}
	if ips[0].String() != "127.0.0.53" || ips[1].String() != "192.168.15.1" || ips[2].String() != "fe80::1" {
		t.Fatalf("unexpected parsed IPs: %v", ips)
	}
}

func TestDiscoverISPResolverFromFiles(t *testing.T) {
	dir := t.TempDir()
	stubPath := filepath.Join(dir, "resolv.conf")
	upstreamPath := filepath.Join(dir, "systemd-resolv.conf")

	if err := os.WriteFile(stubPath, []byte("nameserver 127.0.0.53\n"), 0o600); err != nil {
		t.Fatalf("write stub resolv.conf: %v", err)
	}
	// First IP duplicates Cloudflare (1.1.1.1), second is the real ISP gateway.
	if err := os.WriteFile(upstreamPath, []byte("nameserver 1.1.1.1\nnameserver 192.168.0.1\n"), 0o600); err != nil {
		t.Fatalf("write upstream resolv.conf: %v", err)
	}

	r, ok := discoverISPResolverFromFiles([]string{stubPath, upstreamPath}, DefaultResolvers())
	if !ok {
		t.Fatal("expected ISP resolver to be discovered")
	}
	if r.Name != "isp" || r.Address != "192.168.0.1:53" || !r.IsCustom {
		t.Fatalf("unexpected discovered ISP resolver: %+v", r)
	}
}

func TestDiscoverISPResolverSkipsLoopbackOnly(t *testing.T) {
	dir := t.TempDir()
	stubPath := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(stubPath, []byte("nameserver 127.0.0.53\nnameserver ::1\n"), 0o600); err != nil {
		t.Fatalf("write resolv.conf: %v", err)
	}

	if r, ok := discoverISPResolverFromFiles([]string{stubPath}, DefaultResolvers()); ok {
		t.Fatalf("expected no ISP resolver for loopback-only config, got %+v", r)
	}
}
