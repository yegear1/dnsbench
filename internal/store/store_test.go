package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
)

func TestStoreWALBatchQueryAndPrune(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dnsbench.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	mode, err := st.JournalMode(ctx)
	if err != nil {
		t.Fatalf("JournalMode failed: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", mode)
	}
	autoVacuum, err := st.AutoVacuumMode(ctx)
	if err != nil {
		t.Fatalf("AutoVacuumMode failed: %v", err)
	}
	if autoVacuum != 2 {
		t.Fatalf("expected INCREMENTAL auto_vacuum (2), got %d", autoVacuum)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	samples := []probe.ProbeSample{
		{
			Timestamp:     now.Add(-48 * time.Hour),
			Resolver:      "cloudflare",
			Protocol:      config.ProtocolUDP,
			DomainProfile: config.ProfileCached,
			Domain:        "cloudflare.com",
			RTTMs:         4.2,
			RCode:         "NOERROR",
			ColdTLS:       false,
		},
		{
			Timestamp:     now.Add(-1 * time.Hour),
			Resolver:      "google",
			Protocol:      config.ProtocolDoH,
			DomainProfile: config.ProfileGaming,
			Domain:        "steampowered.com",
			RTTMs:         18.7,
			RCode:         "NOERROR",
			ColdTLS:       true,
		},
		{
			Timestamp:     now,
			Resolver:      "cloudflare",
			Protocol:      config.ProtocolDoT,
			DomainProfile: config.ProfileUncached,
			Domain:        "example.com",
			RTTMs:         12.1,
			RCode:         "NOERROR",
			ColdTLS:       false,
		},
	}

	if err := st.InsertBatch(ctx, samples); err != nil {
		t.Fatalf("InsertBatch failed: %v", err)
	}

	// Filter by resolver
	cfSamples, err := st.QuerySamples(ctx, SampleFilter{Resolver: "cloudflare"})
	if err != nil {
		t.Fatalf("QuerySamples failed: %v", err)
	}
	if len(cfSamples) != 2 {
		t.Fatalf("expected 2 cloudflare samples, got %d", len(cfSamples))
	}

	// Filter by protocol
	dohSamples, err := st.QuerySamples(ctx, SampleFilter{Protocol: config.ProtocolDoH})
	if err != nil {
		t.Fatalf("QuerySamples DoH failed: %v", err)
	}
	if len(dohSamples) != 1 || !dohSamples[0].ColdTLS {
		t.Fatalf("unexpected DoH samples: %+v", dohSamples)
	}

	// Prune samples older than 24h
	deleted, err := st.PruneOlderThan(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("PruneOlderThan failed: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 pruned row, got %d", deleted)
	}

	remaining, err := st.QuerySamples(ctx, SampleFilter{})
	if err != nil {
		t.Fatalf("QuerySamples remaining failed: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining samples, got %d", len(remaining))
	}
}

func TestStoreGeoDNSBatchQueryAndPrune(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "geodns.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	samples := []probe.GeoDNSSample{
		{
			Timestamp:  now.Add(-48 * time.Hour),
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			Domain:     "steampowered.com",
			ResolvedIP: "104.16.0.1",
			IPFamily:   "A",
			Port:       443,
			TCPRTTMs:   11.2,
			TLSRTTMs:   14.5,
			TotalRTTMs: 25.7,
		},
		{
			Timestamp:  now.Add(-2 * time.Hour),
			Resolver:   "google",
			Protocol:   config.ProtocolDoH,
			Domain:     "leagueoflegends.com",
			ResolvedIP: "2606:4700::1",
			IPFamily:   "AAAA",
			Port:       443,
			TCPRTTMs:   15.0,
			TLSRTTMs:   18.3,
			TotalRTTMs: 33.3,
		},
		{
			Timestamp:  now,
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			Domain:     "steampowered.com",
			ResolvedIP: "104.16.0.2",
			IPFamily:   "A",
			Port:       443,
			TCPRTTMs:   9.8,
			TLSRTTMs:   12.1,
			TotalRTTMs: 21.9,
		},
	}

	if err := st.InsertGeoDNSBatch(ctx, samples); err != nil {
		t.Fatalf("InsertGeoDNSBatch failed: %v", err)
	}

	cfSamples, err := st.QueryGeoDNSSamples(ctx, GeoDNSFilter{Resolver: "cloudflare", Domain: "steampowered.com"})
	if err != nil {
		t.Fatalf("QueryGeoDNSSamples failed: %v", err)
	}
	if len(cfSamples) != 2 {
		t.Fatalf("expected 2 cloudflare steampowered.com samples, got %d", len(cfSamples))
	}

	dohSamples, err := st.QueryGeoDNSSamples(ctx, GeoDNSFilter{Protocol: config.ProtocolDoH})
	if err != nil {
		t.Fatalf("QueryGeoDNSSamples DoH failed: %v", err)
	}
	if len(dohSamples) != 1 || dohSamples[0].IPFamily != "AAAA" || dohSamples[0].TotalRTTMs != 33.3 {
		t.Fatalf("unexpected DoH GeoDNS samples: %+v", dohSamples)
	}

	deleted, err := st.PruneOlderThan(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("PruneOlderThan failed: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 pruned geodns row, got %d", deleted)
	}

	remaining, err := st.QueryGeoDNSSamples(ctx, GeoDNSFilter{})
	if err != nil {
		t.Fatalf("QueryGeoDNSSamples remaining failed: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining geodns samples, got %d", len(remaining))
	}
}

func TestStoreHTTPBatchQueryAndPrune(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "http.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	samples := []probe.HTTPSample{
		{
			Timestamp:  now.Add(-48 * time.Hour),
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			URL:        "https://www.cloudflare.com/",
			Domain:     "www.cloudflare.com",
			ResolvedIP: "104.16.132.229",
			StatusCode: 200,
			DNSMs:      5.1,
			TCPMs:      10.2,
			TLSMs:      15.3,
			TTFBMs:     30.4,
			TotalMs:    36.0,
		},
		{
			Timestamp:  now.Add(-2 * time.Hour),
			Resolver:   "google",
			Protocol:   config.ProtocolUDP,
			URL:        "https://example.com/",
			Domain:     "example.com",
			ResolvedIP: "93.184.216.34",
			StatusCode: 200,
			DNSMs:      8.0,
			TCPMs:      12.0,
			TLSMs:      18.0,
			TTFBMs:     35.0,
			TotalMs:    44.0,
		},
		{
			Timestamp:  now,
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			URL:        "https://www.cloudflare.com/",
			Domain:     "www.cloudflare.com",
			ResolvedIP: "104.16.132.229",
			StatusCode: 200,
			DNSMs:      4.5,
			TCPMs:      9.5,
			TLSMs:      14.0,
			TTFBMs:     28.0,
			TotalMs:    33.0,
		},
	}

	if err := st.InsertHTTPBatch(ctx, samples); err != nil {
		t.Fatalf("InsertHTTPBatch failed: %v", err)
	}

	cfSamples, err := st.QueryHTTPSamples(ctx, HTTPFilter{Resolver: "cloudflare", Domain: "www.cloudflare.com"})
	if err != nil {
		t.Fatalf("QueryHTTPSamples failed: %v", err)
	}
	if len(cfSamples) != 2 {
		t.Fatalf("expected 2 cloudflare http samples, got %d", len(cfSamples))
	}

	limited, err := st.QueryHTTPSamples(ctx, HTTPFilter{Limit: 1})
	if err != nil {
		t.Fatalf("QueryHTTPSamples limit failed: %v", err)
	}
	if len(limited) != 1 {
		t.Fatalf("expected 1 limited http sample, got %d", len(limited))
	}

	deleted, err := st.PruneOlderThan(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("PruneOlderThan failed: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 pruned http row, got %d", deleted)
	}

	remaining, err := st.QueryHTTPSamples(ctx, HTTPFilter{})
	if err != nil {
		t.Fatalf("QueryHTTPSamples remaining failed: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining http samples, got %d", len(remaining))
	}
}
