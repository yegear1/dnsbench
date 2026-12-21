package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
	"github.com/ye-sandbox/dnsbench/internal/stats"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

func seedStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Now().UTC()
	if err := st.InsertBatch(context.Background(), []probe.ProbeSample{
		{
			Timestamp:     now.Add(-15 * time.Minute),
			Resolver:      "cloudflare",
			Protocol:      config.ProtocolUDP,
			DomainProfile: config.ProfileCached,
			Domain:        "cloudflare.com",
			RTTMs:         10.0,
			RCode:         "NOERROR",
		},
		{
			Timestamp:     now.Add(-10 * time.Minute),
			Resolver:      "google",
			Protocol:      config.ProtocolDoH,
			DomainProfile: config.ProfileGaming,
			Domain:        "steampowered.com",
			RTTMs:         24.0,
			RCode:         "NOERROR",
			ColdTLS:       true,
		},
	}); err != nil {
		t.Fatalf("insert samples: %v", err)
	}

	if err := st.InsertGeoDNSBatch(context.Background(), []probe.GeoDNSSample{
		{
			Timestamp:  now.Add(-5 * time.Minute),
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			Domain:     "steampowered.com",
			ResolvedIP: "1.2.3.4",
			IPFamily:   "ipv4",
			Port:       443,
			TCPRTTMs:   8.0,
			TLSRTTMs:   12.0,
			TotalRTTMs: 20.0,
		},
	}); err != nil {
		t.Fatalf("insert geodns: %v", err)
	}

	if err := st.InsertHTTPBatch(context.Background(), []probe.HTTPSample{
		{
			Timestamp:  now.Add(-3 * time.Minute),
			Resolver:   "cloudflare",
			Protocol:   config.ProtocolUDP,
			URL:        "https://www.cloudflare.com/",
			Domain:     "www.cloudflare.com",
			ResolvedIP: "104.16.132.229",
			StatusCode: 200,
			DNSMs:      4.5,
			TCPMs:      9.0,
			TLSMs:      13.5,
			TTFBMs:     25.0,
			TotalMs:    30.0,
		},
	}); err != nil {
		t.Fatalf("insert http: %v", err)
	}
	return st
}

func TestServerEndpoints(t *testing.T) {
	st := seedStore(t)
	h := NewHandler(st, Options{
		DefaultSince:  24 * time.Hour,
		PeakStartHour: 18,
		PeakEndHour:   23,
	})

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("unexpected health response: code=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected index response: code=%d", rec.Code)
	}
	for _, needle := range []string{
		"dnsbench telemetry",
		"Resolver Ranking",
		"HTTP End-to-End Breakdown",
		"GeoDNS / CDN Routes",
		"/api/http",
		`id="protocol"`,
		`id="profile"`,
		`id="resolver"`,
		`id="theme-toggle"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("index HTML missing %q", needle)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/api/summary?resolver=cloudflare", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected summary code=%d body=%s", rec.Code, rec.Body.String())
	}
	var rep stats.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if rep.TotalSamples != 1 || len(rep.Groups) != 1 || rep.Groups[0].Resolver != "cloudflare" {
		t.Fatalf("unexpected summary payload: %+v", rep)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/geodns?limit=10", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected geodns code=%d body=%s", rec.Code, rec.Body.String())
	}
	var geo []probe.GeoDNSSample
	if err := json.Unmarshal(rec.Body.Bytes(), &geo); err != nil {
		t.Fatalf("decode geodns: %v", err)
	}
	if len(geo) != 1 || geo[0].ResolvedIP != "1.2.3.4" {
		t.Fatalf("unexpected geodns payload: %+v", geo)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/http?resolver=cloudflare&domain=www.cloudflare.com&limit=10", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected http code=%d body=%s", rec.Code, rec.Body.String())
	}
	var httpSamples []probe.HTTPSample
	if err := json.Unmarshal(rec.Body.Bytes(), &httpSamples); err != nil {
		t.Fatalf("decode http: %v", err)
	}
	if len(httpSamples) != 1 || httpSamples[0].StatusCode != 200 || httpSamples[0].ResolvedIP != "104.16.132.229" {
		t.Fatalf("unexpected http payload: %+v", httpSamples)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/summary?since=not-a-duration", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad since, got %d", rec.Code)
	}
}
