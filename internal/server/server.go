package server

import (
	"context"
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
	_, _ = w.Write([]byte(dashboardHTML))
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

const dashboardHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>dnsbench dashboard</title>
  <style>
    :root {
      color-scheme: light dark;
      --bg: #0f172a;
      --card: #1e293b;
      --text: #e2e8f0;
      --muted: #94a3b8;
      --border: #334155;
      --accent: #38bdf8;
    }
    @media (prefers-color-scheme: light) {
      :root {
        --bg: #f8fafc;
        --card: #ffffff;
        --text: #0f172a;
        --muted: #475569;
        --border: #cbd5e1;
        --accent: #0284c7;
      }
    }
    body {
      margin: 0;
      padding: 24px;
      font-family: ui-sans-serif, system-ui, -apple-system, sans-serif;
      background: var(--bg);
      color: var(--text);
    }
    .wrap { max-width: 1120px; margin: 0 auto; }
    header { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 20px; }
    h1 { margin: 0; font-size: 1.5rem; }
    .controls { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
    select, button {
      background: var(--card);
      color: var(--text);
      border: 1px solid var(--border);
      border-radius: 6px;
      padding: 6px 10px;
      font-size: 0.9rem;
    }
    button { cursor: pointer; border-color: var(--accent); }
    .card {
      background: var(--card);
      border: 1px solid var(--border);
      border-radius: 8px;
      padding: 16px;
      margin-bottom: 20px;
      overflow-x: auto;
    }
    .meta { color: var(--muted); font-size: 0.85rem; margin-bottom: 10px; }
    table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
    th, td { text-align: left; padding: 8px 10px; border-bottom: 1px solid var(--border); white-space: nowrap; }
    th { color: var(--muted); font-weight: 600; }
  </style>
</head>
<body>
  <div class="wrap">
    <header>
      <h1>dnsbench telemetry</h1>
      <div class="controls">
        <label>Window:
          <select id="since">
            <option value="1h">1h</option>
            <option value="6h">6h</option>
            <option value="24h" selected>24h</option>
            <option value="168h">7d</option>
          </select>
        </label>
        <button id="refresh" type="button">Refresh</button>
      </div>
    </header>

    <section class="card">
      <div class="meta" id="summary-meta">Loading summary...</div>
      <table>
        <thead>
          <tr>
            <th>Resolver</th><th>Protocol</th><th>Samples</th><th>Err%</th>
            <th>p50 (ms)</th><th>p95 (ms)</th><th>p99 (ms)</th><th>Jitter (ms)</th>
            <th>Peak p50</th><th>Off-Peak p50</th><th>Score</th>
          </tr>
        </thead>
        <tbody id="summary-body"></tbody>
      </table>
    </section>

    <section class="card">
      <div class="meta">Recent GeoDNS / CDN Route Probes</div>
      <table>
        <thead>
          <tr>
            <th>Timestamp</th><th>Resolver</th><th>Domain</th><th>IP</th>
            <th>Family</th><th>TCP (ms)</th><th>TLS (ms)</th><th>Total (ms)</th><th>Error</th>
          </tr>
        </thead>
        <tbody id="geodns-body"></tbody>
      </table>
    </section>
  </div>
  <script>
    async function load() {
      const since = document.getElementById('since').value;
      const [sumRes, geoRes] = await Promise.all([
        fetch('/api/summary?since=' + encodeURIComponent(since)),
        fetch('/api/geodns?since=' + encodeURIComponent(since) + '&limit=50')
      ]);
      const sum = await sumRes.json();
      const geo = await geoRes.json();

      document.getElementById('summary-meta').textContent =
        'Total samples: ' + (sum.total_samples || 0) + ' | Window: ' + since;

      const sb = document.getElementById('summary-body');
      sb.innerHTML = '';
      for (const g of (sum.groups || [])) {
        const tr = document.createElement('tr');
        const cells = [
          g.resolver, g.protocol, g.overall.count,
          (g.overall.error_rate * 100).toFixed(1) + '%',
          g.overall.p50_ms.toFixed(2), g.overall.p95_ms.toFixed(2),
          g.overall.p99_ms.toFixed(2), g.overall.jitter_ms.toFixed(2),
          g.peak.p50_ms.toFixed(2), g.off_peak.p50_ms.toFixed(2),
          g.composite_score.toFixed(2)
        ];
        for (const c of cells) {
          const td = document.createElement('td');
          td.textContent = c;
          tr.appendChild(td);
        }
        sb.appendChild(tr);
      }

      const gb = document.getElementById('geodns-body');
      gb.innerHTML = '';
      for (const item of (geo || [])) {
        const tr = document.createElement('tr');
        const cells = [
          item.timestamp, item.resolver, item.domain, item.resolved_ip,
          item.ip_family, item.tcp_rtt_ms.toFixed(2), item.tls_rtt_ms.toFixed(2),
          item.total_rtt_ms.toFixed(2), item.error || ''
        ];
        for (const c of cells) {
          const td = document.createElement('td');
          td.textContent = c;
          tr.appendChild(td);
        }
        gb.appendChild(tr);
      }
    }
    document.getElementById('refresh').addEventListener('click', load);
    document.getElementById('since').addEventListener('change', load);
    load();
    setInterval(load, 15000);
  </script>
</body>
</html>`
