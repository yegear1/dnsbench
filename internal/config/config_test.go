package config

import (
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
