package stats

import (
	"math"
	"testing"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestAggregateEmpty(t *testing.T) {
	rep := Aggregate(nil, DefaultOptions())
	if rep.TotalSamples != 0 {
		t.Fatalf("expected 0 total samples, got %d", rep.TotalSamples)
	}
	if len(rep.Groups) != 0 {
		t.Fatalf("expected 0 groups, got %d", len(rep.Groups))
	}
}

func TestAggregatePercentilesJitterAndErrors(t *testing.T) {
	loc := time.UTC
	peakTime := time.Date(2026, 11, 28, 20, 0, 0, 0, loc)
	offPeakTime := time.Date(2026, 11, 28, 10, 0, 0, 0, loc)

	samples := []probe.ProbeSample{
		{Timestamp: offPeakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 10, RCode: "NOERROR"},
		{Timestamp: offPeakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 20, RCode: "NOERROR"},
		{Timestamp: peakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 30, RCode: "NOERROR"},
		{Timestamp: peakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 40, RCode: "NOERROR"},
		{Timestamp: peakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 50, RCode: "NOERROR"},
		{Timestamp: peakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 0, RCode: "SERVFAIL"},
		{Timestamp: offPeakTime, Resolver: "cloudflare", Protocol: config.ProtocolUDP, RTTMs: 0, Error: "i/o timeout"},
	}

	rep := Aggregate(samples, Options{
		PeakStartHour: 18,
		PeakEndHour:   23,
		Location:      loc,
	})

	if rep.TotalSamples != 7 {
		t.Fatalf("expected 7 total samples, got %d", rep.TotalSamples)
	}
	if len(rep.Groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(rep.Groups))
	}

	g := rep.Groups[0]
	if g.Overall.Count != 7 || g.Overall.SuccessCount != 5 || g.Overall.ErrorCount != 2 {
		t.Fatalf("unexpected overall counts: %+v", g.Overall)
	}
	if !almostEqual(g.Overall.ErrorRate, 2.0/7.0, 1e-6) {
		t.Fatalf("expected error rate 2/7, got %v", g.Overall.ErrorRate)
	}
	if !almostEqual(g.Overall.P50Ms, 30, 1e-6) {
		t.Fatalf("expected p50 30, got %v", g.Overall.P50Ms)
	}
	if !almostEqual(g.Overall.P95Ms, 48, 1e-6) {
		t.Fatalf("expected p95 48, got %v", g.Overall.P95Ms)
	}
	if !almostEqual(g.Overall.P99Ms, 49.6, 1e-6) {
		t.Fatalf("expected p99 49.6, got %v", g.Overall.P99Ms)
	}
	// Population stddev of [10, 20, 30, 40, 50] is sqrt(200) ~= 14.1421356.
	if !almostEqual(g.Overall.JitterMs, math.Sqrt(200), 1e-6) {
		t.Fatalf("expected jitter %v, got %v", math.Sqrt(200), g.Overall.JitterMs)
	}

	if g.Peak.Count != 4 || g.Peak.SuccessCount != 3 || g.Peak.ErrorCount != 1 {
		t.Fatalf("unexpected peak counts: %+v", g.Peak)
	}
	if g.OffPeak.Count != 3 || g.OffPeak.SuccessCount != 2 || g.OffPeak.ErrorCount != 1 {
		t.Fatalf("unexpected off-peak counts: %+v", g.OffPeak)
	}
	if g.CompositeScore <= 0 || g.CompositeScore >= 100 {
		t.Fatalf("expected composite score in (0, 100), got %v", g.CompositeScore)
	}
}

func TestAggregateAllErrorsAndRanking(t *testing.T) {
	loc := time.UTC
	ts := time.Date(2026, 11, 28, 12, 0, 0, 0, loc)

	samples := []probe.ProbeSample{
		{Timestamp: ts, Resolver: "slow", Protocol: config.ProtocolUDP, RTTMs: 120, RCode: "NOERROR"},
		{Timestamp: ts, Resolver: "fast", Protocol: config.ProtocolDoH, RTTMs: 12, RCode: "NOERROR", ColdTLS: true},
		{Timestamp: ts, Resolver: "broken", Protocol: config.ProtocolTCP, RTTMs: 0, Error: "connection refused"},
	}

	rep := Aggregate(samples, Options{PeakStartHour: 18, PeakEndHour: 23, Location: loc})
	if len(rep.Groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(rep.Groups))
	}

	if rep.Groups[0].Resolver != "fast" {
		t.Fatalf("expected fast resolver first, got %s", rep.Groups[0].Resolver)
	}
	if rep.Groups[0].ColdTLSCount != 1 {
		t.Fatalf("expected cold TLS count 1, got %d", rep.Groups[0].ColdTLSCount)
	}
	if rep.Groups[1].Resolver != "slow" {
		t.Fatalf("expected slow resolver second, got %s", rep.Groups[1].Resolver)
	}
	if rep.Groups[2].Resolver != "broken" || rep.Groups[2].CompositeScore != 0 {
		t.Fatalf("expected broken resolver last with score 0, got %+v", rep.Groups[2])
	}
}
