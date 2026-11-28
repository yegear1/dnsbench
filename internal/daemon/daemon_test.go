package daemon

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
)

type fakeProber struct {
	mu          sync.Mutex
	probeCycles int
	geoCycles   int
	httpCycles  int
	tlsResets   int
}

func (f *fakeProber) RunCycle(_ context.Context, resolvers []config.Resolver, domains []config.TargetDomain) ([]probe.ProbeSample, error) {
	f.mu.Lock()
	f.probeCycles++
	f.mu.Unlock()
	return []probe.ProbeSample{
		{
			Timestamp:     time.Now().UTC(),
			Resolver:      resolvers[0].Name,
			Protocol:      config.ProtocolUDP,
			DomainProfile: domains[0].Profile,
			Domain:        domains[0].Domain,
			RTTMs:         12.3,
			RCode:         "NOERROR",
		},
	}, nil
}

func (f *fakeProber) RunGeoDNSCycle(_ context.Context, resolvers []config.Resolver, _ []config.TargetDomain, opts probe.GeoDNSOptions) ([]probe.GeoDNSSample, error) {
	f.mu.Lock()
	f.geoCycles++
	f.mu.Unlock()
	return []probe.GeoDNSSample{
		{
			Timestamp:  time.Now().UTC(),
			Resolver:   resolvers[0].Name,
			Protocol:   config.ProtocolUDP,
			Domain:     "steampowered.com",
			ResolvedIP: "1.2.3.4",
			IPFamily:   "ipv4",
			Port:       opts.Port,
			TCPRTTMs:   8.5,
			TotalRTTMs: 18.5,
		},
	}, nil
}

func (f *fakeProber) RunHTTPCycle(_ context.Context, resolvers []config.Resolver, urls []string) ([]probe.HTTPSample, error) {
	f.mu.Lock()
	f.httpCycles++
	f.mu.Unlock()
	targetURL := "https://example.com/"
	if len(urls) > 0 {
		targetURL = urls[0]
	}
	return []probe.HTTPSample{
		{
			Timestamp:  time.Now().UTC(),
			Resolver:   resolvers[0].Name,
			Protocol:   config.ProtocolUDP,
			URL:        targetURL,
			Domain:     "example.com",
			ResolvedIP: "93.184.216.34",
			StatusCode: 200,
			DNSMs:      4.0,
			TCPMs:      8.0,
			TLSMs:      12.0,
			TTFBMs:     24.0,
			TotalMs:    28.0,
		},
	}, nil
}

func (f *fakeProber) ResetTLSState() {
	f.mu.Lock()
	f.tlsResets++
	f.mu.Unlock()
}

type fakeStore struct {
	mu           sync.Mutex
	probeBatches int
	geoBatches   int
	httpBatches  int
	pruneCalls   int
	lastCutoff   time.Time
}

func (s *fakeStore) InsertBatch(_ context.Context, samples []probe.ProbeSample) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(samples) > 0 {
		s.probeBatches++
	}
	return nil
}

func (s *fakeStore) InsertGeoDNSBatch(_ context.Context, samples []probe.GeoDNSSample) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(samples) > 0 {
		s.geoBatches++
	}
	return nil
}

func (s *fakeStore) InsertHTTPBatch(_ context.Context, samples []probe.HTTPSample) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(samples) > 0 {
		s.httpBatches++
	}
	return nil
}

func (s *fakeStore) PruneOlderThan(_ context.Context, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneCalls++
	s.lastCutoff = cutoff
	return 2, nil
}

func testConfig() config.Config {
	return config.Config{
		DBPath:         ":memory:",
		Interval:       15 * time.Millisecond,
		Timeout:        500 * time.Millisecond,
		RetentionDays:  7,
		HTTPAddr:       "127.0.0.1:0",
		StaggerSpacing: 0,
		Resolvers:      config.DefaultResolvers()[:1],
		Domains:        config.DefaultDomains(),
		HTTPTargets:    config.DefaultHTTPTargets(),
	}
}

func TestRunnerOnce(t *testing.T) {
	prober := &fakeProber{}
	st := &fakeStore{}
	var logs bytes.Buffer

	runner, err := NewRunner(prober, st, Options{
		Config:      testConfig(),
		GeoDNSEvery: 1,
		HTTPEvery:   1,
		Once:        true,
		LogOut:      &logs,
	})
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}

	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("run once: %v", err)
	}

	if prober.probeCycles != 1 || prober.geoCycles != 1 || prober.httpCycles != 1 {
		t.Fatalf("expected 1 probe, 1 geodns, and 1 http cycle, got probe=%d geo=%d http=%d",
			prober.probeCycles, prober.geoCycles, prober.httpCycles)
	}
	if st.probeBatches != 1 || st.geoBatches != 1 || st.httpBatches != 1 || st.pruneCalls != 1 {
		t.Fatalf("unexpected store counts: probe=%d geo=%d http=%d prune=%d",
			st.probeBatches, st.geoBatches, st.httpBatches, st.pruneCalls)
	}

	logOutput := logs.String()
	expected := []string{
		"cycle 1 starting (resolvers=1 domains=",
		"cycle 1: dns probe starting (resolvers=1 domains=",
		"cycle 1: dns probe finished (samples=1 duration=",
		"cycle 1: geodns probe starting (resolvers=1 domains=",
		"cycle 1: geodns probe finished (samples=1 duration=",
		"cycle 1: http probe starting (resolvers=1 targets=",
		"cycle 1: http probe finished (samples=1 duration=",
		"cycle 1 finished (duration=",
		"run finished (cycles=1 duration=",
	}
	for _, want := range expected {
		if !strings.Contains(logOutput, want) {
			t.Fatalf("expected log output to contain %q, got:\n%s", want, logOutput)
		}
	}
}

func TestRunnerProgressLogsWithClockAndSkippedPhases(t *testing.T) {
	prober := &fakeProber{}
	st := &fakeStore{}
	var logs bytes.Buffer

	var mu sync.Mutex
	current := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	stepClock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		current = current.Add(100 * time.Millisecond)
		return current
	}

	runner, err := NewRunner(prober, st, Options{
		Config:      testConfig(),
		GeoDNSEvery: 2,
		HTTPEvery:   0,
		LogOut:      &logs,
		Now:         stepClock,
	})
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()

	if err := runner.Run(ctx); err != nil {
		t.Fatalf("run: %v", err)
	}

	logOutput := logs.String()
	for _, want := range []string{
		"cycle 1 starting",
		"cycle 1: dns probe starting",
		"cycle 1: dns probe finished (samples=1 duration=100ms)",
		"cycle 1: geodns probe starting",
		"cycle 1: geodns probe finished (samples=1 duration=100ms)",
		"cycle 1 finished (duration=600ms)",
		"cycle 2 starting",
		"cycle 2: dns probe finished (samples=1 duration=100ms)",
		"run finished (cycles=",
	} {
		if !strings.Contains(logOutput, want) {
			t.Fatalf("expected log output to contain %q, got:\n%s", want, logOutput)
		}
	}

	for _, unwanted := range []string{
		"cycle 1: http probe",
		"cycle 2: geodns probe",
		"cycle 2: http probe",
	} {
		if strings.Contains(logOutput, unwanted) {
			t.Fatalf("did not expect log output to contain %q, got:\n%s", unwanted, logOutput)
		}
	}
}

func TestRunnerContinuousSchedulesGeoDNSColdTLSAndPrune(t *testing.T) {
	prober := &fakeProber{}
	st := &fakeStore{}

	runner, err := NewRunner(prober, st, Options{
		Config:        testConfig(),
		GeoDNSEvery:   2,
		ColdTLSEvery:  2,
		PruneInterval: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Millisecond)
	defer cancel()

	if err := runner.Run(ctx); err != nil {
		t.Fatalf("run continuous: %v", err)
	}

	prober.mu.Lock()
	cycles := prober.probeCycles
	geo := prober.geoCycles
	resets := prober.tlsResets
	prober.mu.Unlock()

	if cycles < 3 {
		t.Fatalf("expected at least 3 probe cycles, got %d", cycles)
	}
	if geo < 2 {
		t.Fatalf("expected at least 2 geodns cycles, got %d", geo)
	}
	if resets < 1 {
		t.Fatalf("expected at least 1 TLS reset, got %d", resets)
	}
	if st.pruneCalls < 2 {
		t.Fatalf("expected at least 2 prune calls, got %d", st.pruneCalls)
	}
}
