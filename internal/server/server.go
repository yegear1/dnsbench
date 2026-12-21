package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
	"github.com/ye-sandbox/dnsbench/internal/stats"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

//go:embed dashboard.html
var dashboardHTML []byte

// ReadStore defines the read-only queries served by the HTTP dashboard and API.
type ReadStore interface {
	QuerySamples(ctx context.Context, filter store.SampleFilter) ([]probe.ProbeSample, error)
	QueryGeoDNSSamples(ctx context.Context, filter store.GeoDNSFilter) ([]probe.GeoDNSSample, error)
	QueryHTTPSamples(ctx context.Context, filter store.HTTPFilter) ([]probe.HTTPSample, error)
}

// Options configures default query windows for the HTTP server.
type Options struct {
	DefaultSince  time.Duration
	PeakStartHour int
	PeakEndHour   int
}

// Server exposes the local dnsbench dashboard and JSON API.
type Server struct {
	store ReadStore
	opts  Options
}

// NewHandler builds an http.Handler serving the dashboard and JSON API endpoints.
func NewHandler(st ReadStore, opts Options) http.Handler {
	if opts.DefaultSince <= 0 {
		opts.DefaultSince = 24 * time.Hour
	}
	if opts.PeakStartHour < 0 || opts.PeakStartHour > 23 {
		opts.PeakStartHour = 18
	}
	if opts.PeakEndHour < 0 || opts.PeakEndHour > 23 {
		opts.PeakEndHour = 23
	}

	s := &Server{store: st, opts: opts}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/summary", s.handleSummary)
	mux.HandleFunc("GET /api/geodns", s.handleGeoDNS)
	mux.HandleFunc("GET /api/http", s.handleHTTP)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(dashboardHTML)
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := time.Now()

	since, err := parseSince(q.Get("since"), s.opts.DefaultSince, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid since: %v", err))
		return
	}
	until, err := parseTimeOrDuration(q.Get("until"), now)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid until: %v", err))
		return
	}

	peakStart, err := parseHourParam(q.Get("peak_start"), s.opts.PeakStartHour)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid peak_start: %v", err))
		return
	}
	peakEnd, err := parseHourParam(q.Get("peak_end"), s.opts.PeakEndHour)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid peak_end: %v", err))
		return
	}

	samples, err := s.store.QuerySamples(r.Context(), store.SampleFilter{
		Resolver:      strings.TrimSpace(q.Get("resolver")),
		Protocol:      config.Protocol(strings.TrimSpace(q.Get("protocol"))),
		DomainProfile: config.DomainProfile(strings.TrimSpace(q.Get("profile"))),
		Since:         since,
		Until:         until,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("query samples: %v", err))
		return
	}

	rep := stats.Aggregate(samples, stats.Options{
		PeakStartHour: peakStart,
		PeakEndHour:   peakEnd,
		Location:      time.Local,
	})
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleGeoDNS(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := time.Now()

	since, err := parseSince(q.Get("since"), s.opts.DefaultSince, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid since: %v", err))
		return
	}
	until, err := parseTimeOrDuration(q.Get("until"), now)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid until: %v", err))
		return
	}

	limit := 100
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "limit must be a non-negative integer")
			return
		}
		limit = parsed
	}

	samples, err := s.store.QueryGeoDNSSamples(r.Context(), store.GeoDNSFilter{
		Resolver: strings.TrimSpace(q.Get("resolver")),
		Protocol: config.Protocol(strings.TrimSpace(q.Get("protocol"))),
		Domain:   strings.TrimSpace(q.Get("domain")),
		Since:    since,
		Until:    until,
		Limit:    limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("query geodns samples: %v", err))
		return
	}
	if samples == nil {
		samples = []probe.GeoDNSSample{}
	}
	writeJSON(w, http.StatusOK, samples)
}

func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := time.Now()

	since, err := parseSince(q.Get("since"), s.opts.DefaultSince, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid since: %v", err))
		return
	}
	until, err := parseTimeOrDuration(q.Get("until"), now)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid until: %v", err))
		return
	}

	limit := 100
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "limit must be a non-negative integer")
			return
		}
		limit = parsed
	}

	samples, err := s.store.QueryHTTPSamples(r.Context(), store.HTTPFilter{
		Resolver: strings.TrimSpace(q.Get("resolver")),
		Domain:   strings.TrimSpace(q.Get("domain")),
		Since:    since,
		Until:    until,
		Limit:    limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("query http samples: %v", err))
		return
	}
	if samples == nil {
		samples = []probe.HTTPSample{}
	}
	writeJSON(w, http.StatusOK, samples)
}

func parseSince(raw string, defaultWindow time.Duration, now time.Time) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return now.Add(-defaultWindow), nil
	}
	return parseTimeOrDuration(raw, now)
}

func parseHourParam(raw string, fallback int) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	val, err := strconv.Atoi(trimmed)
	if err != nil || val < 0 || val > 23 {
		return 0, fmt.Errorf("expected hour 0..23, got %q", raw)
	}
	return val, nil
}

func parseTimeOrDuration(raw string, now time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, nil
	}
	if d, err := time.ParseDuration(trimmed); err == nil {
		if d < 0 {
			d = -d
		}
		return now.Add(-d), nil
	}
	t, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, fmt.Errorf("expected RFC3339 timestamp or duration: %w", err)
	}
	return t, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
