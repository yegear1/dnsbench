package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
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

	httpSamples := []probe.HTTPSample{
		{
			Timestamp:  now.Add(-45 * time.Minute),
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			URL:        "https://www.cloudflare.com/",
			Domain:     "www.cloudflare.com",
			ResolvedIP: "104.16.132.229",
			StatusCode: 200,
			DNSMs:      4.0,
			TCPMs:      8.0,
			TLSMs:      12.0,
			TTFBMs:     22.0,
			TotalMs:    26.0,
		},
		{
			Timestamp:  now.Add(-15 * time.Minute),
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			URL:        "https://www.cloudflare.com/",
			Domain:     "www.cloudflare.com",
			ResolvedIP: "104.16.132.229",
			StatusCode: 200,
			DNSMs:      6.0,
			TCPMs:      10.0,
			TLSMs:      14.0,
			TTFBMs:     26.0,
			TotalMs:    32.0,
		},
	}
	if err := st.InsertHTTPBatch(context.Background(), httpSamples); err != nil {
		t.Fatalf("insert http batch: %v", err)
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

func TestExportCSVAndJSONCLI(t *testing.T) {
	dbPath := seedTestDB(t)
	var stdout, stderr bytes.Buffer

	code := runWithIO([]string{"export", "--db", dbPath, "--format", "csv", "--resolver", "cloudflare"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for csv export, got %d (stderr: %s)", code, stderr.String())
	}
	rows, err := csv.NewReader(&stdout).ReadAll()
	if err != nil {
		t.Fatalf("parse exported csv: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected header + 2 rows, got %d", len(rows))
	}

	outFile := filepath.Join(t.TempDir(), "export.json")
	stdout.Reset()
	stderr.Reset()
	code = runWithIO([]string{"export", "--db", dbPath, "--format", "json", "--out", outFile}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for json file export, got %d (stderr: %s)", code, stderr.String())
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	var samples []probe.ProbeSample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatalf("unmarshal exported json: %v", err)
	}
	if len(samples) != 3 {
		t.Fatalf("expected 3 exported samples, got %d", len(samples))
	}

	stdout.Reset()
	stderr.Reset()
	code = runWithIO([]string{"export", "--db", dbPath, "--kind", "invalid"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid kind, got %d", code)
	}
}

func TestRunAndServeFlagValidation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runWithIO([]string{"run", "--geodns-every", "-1"}, &stdout, &stderr); code != 2 {
		t.Fatalf("expected exit 2 for negative geodns-every, got %d", code)
	}
	if code := runWithIO([]string{"run", "--http-every", "-1"}, &stdout, &stderr); code != 2 {
		t.Fatalf("expected exit 2 for negative http-every, got %d", code)
	}
	if code := runWithIO([]string{"serve", "--since", "-5m"}, &stdout, &stderr); code != 2 {
		t.Fatalf("expected exit 2 for negative serve --since, got %d", code)
	}
}

func TestReportHTTPTableAndJSON(t *testing.T) {
	dbPath := seedTestDB(t)

	var stdout, stderr bytes.Buffer
	code := runWithIO([]string{"report", "--db", dbPath, "--http", "--format", "table"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for http table report, got %d (stderr: %s)", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "DNS_P50(ms)") || !strings.Contains(out, "www.cloudflare.com") {
		t.Fatalf("unexpected http table output:\n%s", out)
	}

	stdout.Reset()
	stderr.Reset()
	code = runWithIO([]string{"report", "--db", dbPath, "--http", "--format", "json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for http json report, got %d (stderr: %s)", code, stderr.String())
	}

	var rep stats.HTTPReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal http json report: %v\noutput:\n%s", err, stdout.String())
	}
	if rep.TotalSamples != 2 || len(rep.Groups) != 1 || rep.Groups[0].DNSP50Ms != 5.0 || rep.Groups[0].TotalP50Ms != 29.0 {
		t.Fatalf("unexpected http json report: %+v", rep)
	}
}
