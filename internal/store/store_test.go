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
