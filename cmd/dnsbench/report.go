package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/stats"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

func runReport(args []string, stdout, stderr io.Writer) int {
	defaultDB := strings.TrimSpace(os.Getenv("DNSBENCH_DB_PATH"))
	if defaultDB == "" {
		defaultDB = "./data/dnsbench.db"
	}

	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dbPath := fs.String("db", defaultDB, "Path to SQLite database file")
	resolver := fs.String("resolver", "", "Filter by resolver name")
	protocol := fs.String("protocol", "", "Filter by protocol (udp, tcp, dot, doh)")
	profile := fs.String("profile", "", "Filter by domain profile (cached, uncached, gaming)")
	sinceStr := fs.String("since", "", "Start time (RFC3339 or relative duration like 24h)")
	untilStr := fs.String("until", "", "End time (RFC3339)")
	peakStart := fs.Int("peak-start", 18, "Peak window start hour (0-23)")
	peakEnd := fs.Int("peak-end", 23, "Peak window end hour (0-23)")
	httpMode := fs.Bool("http", false, "Report aggregated HTTP end-to-end probe medians (p50)")
	format := fs.String("format", "table", "Output format (table or json)")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *peakStart < 0 || *peakStart > 23 || *peakEnd < 0 || *peakEnd > 23 {
		fmt.Fprintln(stderr, "error: --peak-start and --peak-end must be between 0 and 23")
		return 2
	}
	if *format != "table" && *format != "json" {
		fmt.Fprintf(stderr, "error: unsupported --format %q (expected table or json)\n", *format)
		return 2
	}

	now := time.Now()
	sinceTime, err := parseTimeOrDuration(*sinceStr, now)
	if err != nil {
		fmt.Fprintf(stderr, "error: invalid --since %q: %v\n", *sinceStr, err)
		return 2
	}
	untilTime, err := parseTimeOrDuration(*untilStr, now)
	if err != nil {
		fmt.Fprintf(stderr, "error: invalid --until %q: %v\n", *untilStr, err)
		return 2
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: open store %q: %v\n", *dbPath, err)
		return 1
	}
	defer st.Close()

	if *httpMode {
		return runHTTPReport(st, strings.TrimSpace(*resolver), sinceTime, untilTime, *format, stdout, stderr)
	}

	samples, err := st.QuerySamples(context.Background(), store.SampleFilter{
		Resolver:      strings.TrimSpace(*resolver),
		Protocol:      config.Protocol(strings.TrimSpace(*protocol)),
		DomainProfile: config.DomainProfile(strings.TrimSpace(*profile)),
		Since:         sinceTime,
		Until:         untilTime,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: query samples: %v\n", err)
		return 1
	}

	rep := stats.Aggregate(samples, stats.Options{
		PeakStartHour: *peakStart,
		PeakEndHour:   *peakEnd,
		Location:      time.Local,
	})

	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "error: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	renderTable(stdout, rep)
	return 0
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

func renderTable(w io.Writer, rep stats.Report) {
	if rep.TotalSamples == 0 || len(rep.Groups) == 0 {
		fmt.Fprintln(w, "No probe samples found.")
		return
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RESOLVER\tPROTO\tSAMPLES\tERR%\tP50(ms)\tP95(ms)\tP99(ms)\tJITTER(ms)\tPEAK_P50\tOFFPEAK_P50\tSCORE")
	for _, g := range rep.Groups {
		fmt.Fprintf(
			tw,
			"%s\t%s\t%d\t%.1f%%\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\n",
			g.Resolver,
			g.Protocol,
			g.Overall.Count,
			g.Overall.ErrorRate*100.0,
			g.Overall.P50Ms,
			g.Overall.P95Ms,
			g.Overall.P99Ms,
			g.Overall.JitterMs,
			g.Peak.P50Ms,
			g.OffPeak.P50Ms,
			g.CompositeScore,
		)
	}
	_ = tw.Flush()
}

func runHTTPReport(
	st *store.Store,
	resolver string,
	sinceTime time.Time,
	untilTime time.Time,
	format string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	samples, err := st.QueryHTTPSamples(context.Background(), store.HTTPFilter{
		Resolver: resolver,
		Since:    sinceTime,
		Until:    untilTime,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: query http samples: %v\n", err)
		return 1
	}

	rep := stats.AggregateHTTP(samples)
	if format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "error: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	renderHTTPTable(stdout, rep)
	return 0
}

func renderHTTPTable(w io.Writer, rep stats.HTTPReport) {
	if rep.TotalSamples == 0 || len(rep.Groups) == 0 {
		fmt.Fprintln(w, "No HTTP probe samples found.")
		return
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RESOLVER\tDOMAIN\tSAMPLES\tERR%\tDNS_P50(ms)\tTCP_P50(ms)\tTLS_P50(ms)\tTTFB_P50(ms)\tTOTAL_P50(ms)")
	for _, g := range rep.Groups {
		fmt.Fprintf(
			tw,
			"%s\t%s\t%d\t%.1f%%\t%.2f\t%.2f\t%.2f\t%.2f\t%.2f\n",
			g.Resolver,
			g.Domain,
			g.Count,
			g.ErrorRate*100.0,
			g.DNSP50Ms,
			g.TCPP50Ms,
			g.TLSP50Ms,
			g.TTFBP50Ms,
			g.TotalP50Ms,
		)
	}
	_ = tw.Flush()
}
