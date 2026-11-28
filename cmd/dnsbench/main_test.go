package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
	"github.com/ye-sandbox/dnsbench/internal/stats"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

func TestRunSmoke(t *testing.T) {
	if code := run([]string{"--version"}); code != 0 {
		t.Fatalf("expected exit code 0 for --version, got %d", code)
	}
	if code := run(nil); code != 0 {
		t.Fatalf("expected exit code 0 for default usage, got %d", code)
	}
}

func seedTestDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "dnsbench.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	samples := []probe.ProbeSample{
		{
			Timestamp:     now.Add(-2 * time.Hour),
			Resolver:      "cloudflare",
			Protocol:      config.ProtocolUDP,
			DomainProfile: config.ProfileCached,
			Domain:        "cloudflare.com",
			RTTMs:         11.5,
			RCode:         "NOERROR",
		},
		{
			Timestamp:     now.Add(-1 * time.Hour),
			Resolver:      "cloudflare",
			Protocol:      config.ProtocolUDP,
			DomainProfile: config.ProfileCached,
			Domain:        "google.com",
			RTTMs:         15.5,
			RCode:         "NOERROR",
		},
		{
			Timestamp:     now.Add(-30 * time.Minute),
			Resolver:      "google",
			Protocol:      config.ProtocolDoH,
			DomainProfile: config.ProfileGaming,
			Domain:        "steampowered.com",
			RTTMs:         28.0,
			RCode:         "NOERROR",
			ColdTLS:       true,
		},
	}

	if err := st.InsertBatch(context.Background(), samples); err != nil {
		t.Fatalf("insert batch: %v", err)
	}
	return dbPath
}

func TestReportTableAndJSON(t *testing.T) {
	dbPath := seedTestDB(t)

	var stdout, stderr bytes.Buffer
	code := runWithIO([]string{"report", "--db", dbPath, "--format", "table"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for table report, got %d (stderr: %s)", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "RESOLVER") || !strings.Contains(out, "cloudflare") || !strings.Contains(out, "google") {
		t.Fatalf("unexpected table output:\n%s", out)
	}

	stdout.Reset()
	stderr.Reset()
	code = runWithIO([]string{"report", "--db", dbPath, "--format", "json", "--resolver", "cloudflare"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for json report, got %d (stderr: %s)", code, stderr.String())
	}

	var rep stats.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal json report: %v\noutput:\n%s", err, stdout.String())
	}
	if rep.TotalSamples != 2 || len(rep.Groups) != 1 || rep.Groups[0].Resolver != "cloudflare" {
		t.Fatalf("unexpected filtered json report: %+v", rep)
	}
}

func TestReportEmptyAndInvalidFlags(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "empty.db")
	var stdout, stderr bytes.Buffer

	code := runWithIO([]string{"report", "--db", dbPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for empty db, got %d", code)
	}
	if !strings.Contains(stdout.String(), "No probe samples found.") {
		t.Fatalf("expected empty message, got %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runWithIO([]string{"report", "--db", dbPath, "--format", "xml"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid format, got %d", code)
	}
}
