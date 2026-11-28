package stats

import (
	"math"
	"sort"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
)

const (
	defaultPeakStartHour = 18
	defaultPeakEndHour   = 23
)

// Options configures statistical aggregation and peak/off-peak classification.
type Options struct {
	PeakStartHour int
	PeakEndHour   int
	Location      *time.Location
}

// WindowStats holds aggregated latency, jitter, and reliability metrics for a sample window.
type WindowStats struct {
	Count        int     `json:"count"`
	SuccessCount int     `json:"success_count"`
	ErrorCount   int     `json:"error_count"`
	ErrorRate    float64 `json:"error_rate"`
	P50Ms        float64 `json:"p50_ms"`
	P95Ms        float64 `json:"p95_ms"`
	P99Ms        float64 `json:"p99_ms"`
	JitterMs     float64 `json:"jitter_ms"`
}

// GroupStats holds aggregated metrics for a single (Resolver, Protocol) pair.
type GroupStats struct {
	Resolver       string          `json:"resolver"`
	Protocol       config.Protocol `json:"protocol"`
	Overall        WindowStats     `json:"overall"`
	Peak           WindowStats     `json:"peak"`
	OffPeak        WindowStats     `json:"off_peak"`
	ColdTLSCount   int             `json:"cold_tls_count"`
	CompositeScore float64         `json:"composite_score"`
}

// Report contains the ranked statistical summary across all probe samples.
type Report struct {
	TotalSamples int          `json:"total_samples"`
	Groups       []GroupStats `json:"groups"`
}

type groupKey struct {
	resolver string
	protocol config.Protocol
}

type groupBucket struct {
	overall []probe.ProbeSample
	peak    []probe.ProbeSample
	offPeak []probe.ProbeSample
	coldTLS int
}

// DefaultOptions returns the default aggregation options (18:00-23:59 local peak window).
func DefaultOptions() Options {
	return Options{
		PeakStartHour: defaultPeakStartHour,
		PeakEndHour:   defaultPeakEndHour,
		Location:      time.Local,
	}
}

func normalizeOptions(opts Options) Options {
	if opts.PeakStartHour < 0 || opts.PeakStartHour > 23 {
		opts.PeakStartHour = defaultPeakStartHour
	}
	if opts.PeakEndHour < 0 || opts.PeakEndHour > 23 {
		opts.PeakEndHour = defaultPeakEndHour
	}
	if opts.Location == nil {
		opts.Location = time.Local
	}
	return opts
}

// Aggregate computes percentiles, jitter, error rates, peak/off-peak breakdowns, and composite scores.
func Aggregate(samples []probe.ProbeSample, opts Options) Report {
	cfg := normalizeOptions(opts)
	buckets := make(map[groupKey]*groupBucket)

	for _, s := range samples {
		key := groupKey{resolver: s.Resolver, protocol: s.Protocol}
		b, ok := buckets[key]
		if !ok {
			b = &groupBucket{}
			buckets[key] = b
		}
		b.overall = append(b.overall, s)
		if s.ColdTLS {
			b.coldTLS++
		}
		if isPeakHour(s.Timestamp.In(cfg.Location).Hour(), cfg.PeakStartHour, cfg.PeakEndHour) {
			b.peak = append(b.peak, s)
		} else {
			b.offPeak = append(b.offPeak, s)
		}
	}

	groups := make([]GroupStats, 0, len(buckets))
	for key, b := range buckets {
		overall := computeWindow(b.overall)
		groups = append(groups, GroupStats{
			Resolver:       key.resolver,
			Protocol:       key.protocol,
			Overall:        overall,
			Peak:           computeWindow(b.peak),
			OffPeak:        computeWindow(b.offPeak),
			ColdTLSCount:   b.coldTLS,
			CompositeScore: computeCompositeScore(overall),
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].CompositeScore != groups[j].CompositeScore {
			return groups[i].CompositeScore > groups[j].CompositeScore
		}
		if groups[i].Resolver != groups[j].Resolver {
			return groups[i].Resolver < groups[j].Resolver
		}
		return groups[i].Protocol < groups[j].Protocol
	})

	return Report{
		TotalSamples: len(samples),
		Groups:       groups,
	}
}

func isPeakHour(hour, startHour, endHour int) bool {
	if startHour <= endHour {
		return hour >= startHour && hour <= endHour
	}
	// Wraparound window (e.g., 22:00 to 02:59).
	return hour >= startHour || hour <= endHour
}

func isSampleSuccess(s probe.ProbeSample) bool {
	if s.Error != "" {
		return false
	}
	// INVARIANT: Non-NOERROR RCodes (e.g., SERVFAIL, REFUSED, TIMEOUT) count as DNS errors even if transport succeeded.
	if s.RCode != "" && s.RCode != "NOERROR" {
		return false
	}
	return true
}

func computeWindow(samples []probe.ProbeSample) WindowStats {
	total := len(samples)
	if total == 0 {
		return WindowStats{}
	}

	rtts := make([]float64, 0, total)
	errCount := 0
	for _, s := range samples {
		if !isSampleSuccess(s) {
			errCount++
			continue
		}
		rtts = append(rtts, s.RTTMs)
	}

	sort.Float64s(rtts)
	success := len(rtts)

	return WindowStats{
		Count:        total,
		SuccessCount: success,
		ErrorCount:   errCount,
		ErrorRate:    float64(errCount) / float64(total),
		P50Ms:        percentile(rtts, 50),
		P95Ms:        percentile(rtts, 95),
		P99Ms:        percentile(rtts, 99),
		JitterMs:     stddev(rtts),
	}
}

func percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	rank := (p / 100.0) * float64(n-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	frac := rank - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo])
}

func stddev(values []float64) float64 {
	n := len(values)
	if n < 2 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)

	var sqDiff float64
	for _, v := range values {
		d := v - mean
		sqDiff += d * d
	}
	return math.Sqrt(sqDiff / float64(n))
}

func computeCompositeScore(w WindowStats) float64 {
	if w.SuccessCount == 0 {
		return 0
	}
	// Weighted latency + jitter penalty mapped smoothly onto [0, 100] with quadratic error penalty.
	effectiveMs := 0.50*w.P50Ms + 0.35*w.P95Ms + 0.15*w.P99Ms + 0.50*w.JitterMs
	reliability := math.Pow(1.0-w.ErrorRate, 2)
	raw := 100.0 * math.Exp(-effectiveMs/150.0) * reliability
	if raw < 0 {
		return 0
	}
	if raw > 100 {
		return 100
	}
	return math.Round(raw*100) / 100
}

// HTTPGroupStats holds median (p50) HTTP/HTTPS breakdown latencies for a (Resolver, Domain) pair.
type HTTPGroupStats struct {
	Resolver     string  `json:"resolver"`
	Domain       string  `json:"domain"`
	Count        int     `json:"count"`
	SuccessCount int     `json:"success_count"`
	ErrorCount   int     `json:"error_count"`
	ErrorRate    float64 `json:"error_rate"`
	DNSP50Ms     float64 `json:"dns_p50_ms"`
	TCPP50Ms     float64 `json:"tcp_p50_ms"`
	TLSP50Ms     float64 `json:"tls_p50_ms"`
	TTFBP50Ms    float64 `json:"ttfb_p50_ms"`
	TotalP50Ms   float64 `json:"total_p50_ms"`
}

// HTTPReport contains aggregated HTTP/HTTPS end-to-end latency statistics.
type HTTPReport struct {
	TotalSamples int              `json:"total_samples"`
	Groups       []HTTPGroupStats `json:"groups"`
}

type httpGroupKey struct {
	resolver string
	domain   string
}

// AggregateHTTP computes median (p50) dns_ms, tcp_ms, tls_ms, ttfb_ms, and total_ms per (resolver, domain).
func AggregateHTTP(samples []probe.HTTPSample) HTTPReport {
	buckets := make(map[httpGroupKey][]probe.HTTPSample)
	for _, s := range samples {
		key := httpGroupKey{resolver: s.Resolver, domain: s.Domain}
		buckets[key] = append(buckets[key], s)
	}

	groups := make([]HTTPGroupStats, 0, len(buckets))
	for key, list := range buckets {
		groups = append(groups, computeHTTPGroup(key.resolver, key.domain, list))
	}

	sort.Slice(groups, func(i, j int) bool {
		if (groups[i].SuccessCount > 0) != (groups[j].SuccessCount > 0) {
			return groups[i].SuccessCount > 0
		}
		if groups[i].TotalP50Ms != groups[j].TotalP50Ms {
			return groups[i].TotalP50Ms < groups[j].TotalP50Ms
		}
		if groups[i].Resolver != groups[j].Resolver {
			return groups[i].Resolver < groups[j].Resolver
		}
		return groups[i].Domain < groups[j].Domain
	})

	return HTTPReport{
		TotalSamples: len(samples),
		Groups:       groups,
	}
}

func computeHTTPGroup(resolver, domain string, samples []probe.HTTPSample) HTTPGroupStats {
	total := len(samples)
	dnsVals := make([]float64, 0, total)
	tcpVals := make([]float64, 0, total)
	tlsVals := make([]float64, 0, total)
	ttfbVals := make([]float64, 0, total)
	totalVals := make([]float64, 0, total)
	errCount := 0

	for _, s := range samples {
		if s.Error != "" {
			errCount++
			continue
		}
		dnsVals = append(dnsVals, s.DNSMs)
		tcpVals = append(tcpVals, s.TCPMs)
		tlsVals = append(tlsVals, s.TLSMs)
		ttfbVals = append(ttfbVals, s.TTFBMs)
		totalVals = append(totalVals, s.TotalMs)
	}

	sort.Float64s(dnsVals)
	sort.Float64s(tcpVals)
	sort.Float64s(tlsVals)
	sort.Float64s(ttfbVals)
	sort.Float64s(totalVals)

	success := len(totalVals)
	return HTTPGroupStats{
		Resolver:     resolver,
		Domain:       domain,
		Count:        total,
		SuccessCount: success,
		ErrorCount:   errCount,
		ErrorRate:    float64(errCount) / float64(total),
		DNSP50Ms:     percentile(dnsVals, 50),
		TCPP50Ms:     percentile(tcpVals, 50),
		TLSP50Ms:     percentile(tlsVals, 50),
		TTFBP50Ms:    percentile(ttfbVals, 50),
		TotalP50Ms:   percentile(totalVals, 50),
	}
}
