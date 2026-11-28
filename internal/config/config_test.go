package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultConfigDefaults(t *testing.T) {
	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("DefaultConfig returned unexpected error: %v", err)
	}
	if cfg.Interval != 2*time.Minute {
		t.Fatalf("expected default Interval 2m, got %v", cfg.Interval)
	}
	if cfg.RetentionDays != 14 {
		t.Fatalf("expected default RetentionDays 14, got %d", cfg.RetentionDays)
	}
}

func TestDefaultConfigAndEnvOverrides(t *testing.T) {
	t.Setenv("DNSBENCH_DB_PATH", "/tmp/test-dnsbench.db")
	t.Setenv("DNSBENCH_INTERVAL", "45s")
	t.Setenv("DNSBENCH_TIMEOUT", "1500ms")
	t.Setenv("DNSBENCH_RETENTION_DAYS", "14")
	t.Setenv("DNSBENCH_HTTP_ADDR", "127.0.0.1:9090")
	t.Setenv("DNSBENCH_ISP_RESOLVER", "192.168.1.1")

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("DefaultConfig returned unexpected error: %v", err)
	}
	if cfg.DBPath != "/tmp/test-dnsbench.db" {
		t.Fatalf("unexpected DBPath: %q", cfg.DBPath)
	}
	if cfg.Interval != 45*time.Second {
		t.Fatalf("unexpected Interval: %v", cfg.Interval)
	}
	if cfg.Timeout != 1500*time.Millisecond {
		t.Fatalf("unexpected Timeout: %v", cfg.Timeout)
	}
	if cfg.RetentionDays != 14 {
		t.Fatalf("unexpected RetentionDays: %d", cfg.RetentionDays)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Fatalf("unexpected HTTPAddr: %q", cfg.HTTPAddr)
	}

	var foundISP bool
	for _, r := range cfg.Resolvers {
		if r.Name == "isp" && r.Address == "192.168.1.1:53" && r.IsCustom {
			foundISP = true
			break
		}
	}
	if !foundISP {
		t.Fatalf("expected custom ISP resolver in config, got %+v", cfg.Resolvers)
	}
	if len(cfg.HTTPTargets) == 0 {
		t.Fatal("expected non-empty DefaultHTTPTargets in DefaultConfig")
	}
}

func TestDefaultConfigInvalidEnv(t *testing.T) {
	t.Setenv("DNSBENCH_INTERVAL", "not-a-duration")
	if _, err := DefaultConfig(); err == nil {
		t.Fatal("expected error for invalid DNSBENCH_INTERVAL, got nil")
	}
}

func TestParseCustomResolver(t *testing.T) {
	r, err := ParseCustomResolver("custom", "10.0.0.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Address != "10.0.0.1:53" {
		t.Fatalf("expected 10.0.0.1:53, got %q", r.Address)
	}

	rPort, err := ParseCustomResolver("custom-port", "127.0.0.1:5353")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rPort.Address != "127.0.0.1:5353" {
		t.Fatalf("expected 127.0.0.1:5353, got %q", rPort.Address)
	}

	if _, err := ParseCustomResolver("bad", "not-an-ip"); err == nil {
		t.Fatal("expected error for invalid resolver address, got nil")
	}
}

func TestDefaultResolversIncludeExpectedProviders(t *testing.T) {
	resolvers := DefaultResolvers()
	expected := map[string]struct {
		addr     string
		hasDoT   bool
		hasDoH   bool
	}{
		"cloudflare": {addr: "1.1.1.1:53", hasDoT: true, hasDoH: true},
		"google":     {addr: "8.8.8.8:53", hasDoT: true, hasDoH: true},
		"quad9":      {addr: "9.9.9.9:53", hasDoT: true, hasDoH: true},
		"quad9-ecs":  {addr: "9.9.9.11:53", hasDoT: true, hasDoH: true},
		"opendns":    {addr: "208.67.222.222:53", hasDoT: false, hasDoH: true},
		"controld":   {addr: "76.76.2.0:53", hasDoT: true, hasDoH: true},
		"nextdns":    {addr: "45.90.28.0:53", hasDoT: true, hasDoH: true},
		"adguard":    {addr: "94.140.14.14:53", hasDoT: true, hasDoH: true},
	}

	seen := make(map[string]Resolver, len(resolvers))
	for _, r := range resolvers {
		seen[r.Name] = r
	}

	for name, want := range expected {
		r, ok := seen[name]
		if !ok {
			t.Fatalf("missing default resolver %q", name)
		}
		if r.Address != want.addr {
			t.Fatalf("resolver %q: expected address %q, got %q", name, want.addr, r.Address)
		}
		if want.hasDoT && (r.DoTAddr == "" || r.DoTHost == "") {
			t.Fatalf("resolver %q: expected DoTAddr and DoTHost to be set", name)
		}
		if !want.hasDoT && (r.DoTAddr != "" || r.DoTHost != "") {
			t.Fatalf("resolver %q: expected empty DoT fields, got DoTAddr=%q DoTHost=%q", name, r.DoTAddr, r.DoTHost)
		}
		if want.hasDoH && r.DoHURL == "" {
			t.Fatalf("resolver %q: expected DoHURL to be set", name)
		}
	}
}

func TestParseCustomResolverSpec(t *testing.T) {
	r1, err := ParseCustomResolverSpec("corp=10.0.0.53")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r1.Name != "corp" || r1.Address != "10.0.0.53:53" || !r1.IsCustom {
		t.Fatalf("unexpected resolver: %+v", r1)
	}

	r2, err := ParseCustomResolverSpec("192.168.1.2:5353")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r2.Name != "192.168.1.2:5353" || r2.Address != "192.168.1.2:5353" {
		t.Fatalf("unexpected resolver: %+v", r2)
	}

	r3, err := ParseCustomResolverSpec("mydoh=https://dns.example.com/dns-query")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r3.Name != "mydoh" || r3.DoHURL != "https://dns.example.com/dns-query" || len(r3.Protocols) != 1 || r3.Protocols[0] != ProtocolDoH {
		t.Fatalf("unexpected DoH resolver: %+v", r3)
	}

	if _, err := ParseCustomResolverSpec("bad="); err == nil {
		t.Fatal("expected error for empty target in spec")
	}
}

func TestLoadResolversFileAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "resolvers.json")
	payload := `[
  {
    "name": "custom-dot",
    "address": "10.0.0.2:53",
    "dot_addr": "10.0.0.2:853",
    "dot_host": "dns.internal",
    "protocols": ["udp", "dot"]
  }
]`
	if err := os.WriteFile(filePath, []byte(payload), 0o600); err != nil {
		t.Fatalf("write resolvers file: %v", err)
	}

	t.Setenv("DNSBENCH_RESOLVERS_FILE", filePath)
	t.Setenv("DNSBENCH_RESOLVERS", "extra=10.0.0.3")

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("DefaultConfig returned unexpected error: %v", err)
	}
	if len(cfg.Resolvers) != 2 {
		t.Fatalf("expected 2 resolvers (file + env), got %d (%+v)", len(cfg.Resolvers), cfg.Resolvers)
	}
	if cfg.Resolvers[0].Name != "custom-dot" || cfg.Resolvers[1].Name != "extra" {
		t.Fatalf("unexpected resolvers order/names: %+v", cfg.Resolvers)
	}
}
