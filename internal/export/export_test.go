package export

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
)

func TestWriteSamplesCSVAndJSON(t *testing.T) {
	ts := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	samples := []probe.ProbeSample{
		{
			Timestamp:     ts,
			Resolver:      "cloudflare",
			Protocol:      config.ProtocolDoH,
			DomainProfile: config.ProfileCached,
			Domain:        "cloudflare.com",
			RTTMs:         12.345,
			RCode:         "NOERROR",
			ColdTLS:       true,
		},
	}

	var csvBuf bytes.Buffer
	if err := WriteSamples(&csvBuf, FormatCSV, samples); err != nil {
		t.Fatalf("write samples csv: %v", err)
	}
	rows, err := csv.NewReader(&csvBuf).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 2 || rows[0][0] != "timestamp" || rows[1][1] != "cloudflare" || rows[1][5] != "12.345" {
		t.Fatalf("unexpected csv rows: %+v", rows)
	}

	var jsonBuf bytes.Buffer
	if err := WriteSamples(&jsonBuf, FormatJSON, nil); err != nil {
		t.Fatalf("write empty samples json: %v", err)
	}
	if strings.TrimSpace(jsonBuf.String()) != "[]" {
		t.Fatalf("expected [] for nil samples, got %q", jsonBuf.String())
	}

	jsonBuf.Reset()
	if err := WriteSamples(&jsonBuf, FormatJSON, samples); err != nil {
		t.Fatalf("write samples json: %v", err)
	}
	var decoded []probe.ProbeSample
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("decode samples json: %v", err)
	}
	if len(decoded) != 1 || decoded[0].Resolver != "cloudflare" || !decoded[0].ColdTLS {
		t.Fatalf("unexpected decoded json: %+v", decoded)
	}
}

func TestWriteGeoDNSCSVAndJSON(t *testing.T) {
	ts := time.Date(2026, 11, 28, 12, 5, 0, 0, time.UTC)
	samples := []probe.GeoDNSSample{
		{
			Timestamp:  ts,
			Resolver:   "google",
			Protocol:   config.ProtocolUDP,
			Domain:     "steampowered.com",
			ResolvedIP: "23.45.67.89",
			IPFamily:   "ipv4",
			Port:       443,
			TCPRTTMs:   9.1,
			TLSRTTMs:   14.2,
			TotalRTTMs: 23.3,
		},
	}

	var csvBuf bytes.Buffer
	if err := WriteGeoDNS(&csvBuf, FormatCSV, samples); err != nil {
		t.Fatalf("write geodns csv: %v", err)
	}
	rows, err := csv.NewReader(&csvBuf).ReadAll()
	if err != nil {
		t.Fatalf("parse geodns csv: %v", err)
	}
	if len(rows) != 2 || rows[0][4] != "resolved_ip" || rows[1][4] != "23.45.67.89" {
		t.Fatalf("unexpected geodns csv rows: %+v", rows)
	}

	var jsonBuf bytes.Buffer
	if err := WriteGeoDNS(&jsonBuf, FormatJSON, samples); err != nil {
		t.Fatalf("write geodns json: %v", err)
	}
	var decoded []probe.GeoDNSSample
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("decode geodns json: %v", err)
	}
	if len(decoded) != 1 || decoded[0].ResolvedIP != "23.45.67.89" {
		t.Fatalf("unexpected decoded geodns json: %+v", decoded)
	}
}
