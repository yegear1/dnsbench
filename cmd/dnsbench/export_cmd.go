package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/export"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

func runExport(args []string, stdout, stderr io.Writer) int {
	defaultDB := strings.TrimSpace(os.Getenv("DNSBENCH_DB_PATH"))
	if defaultDB == "" {
		defaultDB = "./data/dnsbench.db"
	}

	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dbPath := fs.String("db", defaultDB, "Path to SQLite database file")
	format := fs.String("format", string(export.FormatCSV), "Output format (csv or json)")
	kind := fs.String("kind", string(export.KindSamples), "Dataset to export (samples or geodns)")
	resolver := fs.String("resolver", "", "Filter by resolver name")
	protocol := fs.String("protocol", "", "Filter by protocol (udp, tcp, dot, doh)")
	profile := fs.String("profile", "", "Filter by domain profile (cached, uncached, gaming)")
	domain := fs.String("domain", "", "Filter by domain (geodns kind only)")
	sinceStr := fs.String("since", "", "Start time (RFC3339 or relative duration like 24h)")
	untilStr := fs.String("until", "", "End time (RFC3339)")
	limit := fs.Int("limit", 0, "Maximum number of rows to export (0 = unlimited)")
	outPath := fs.String("out", "", "Output file path (defaults to stdout)")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	fmtVal := export.Format(strings.TrimSpace(*format))
	if fmtVal != export.FormatCSV && fmtVal != export.FormatJSON {
		fmt.Fprintf(stderr, "error: unsupported --format %q (expected csv or json)\n", *format)
		return 2
	}
	kindVal := export.Kind(strings.TrimSpace(*kind))
	if kindVal != export.KindSamples && kindVal != export.KindGeoDNS {
		fmt.Fprintf(stderr, "error: unsupported --kind %q (expected samples or geodns)\n", *kind)
		return 2
	}
	if *limit < 0 {
		fmt.Fprintln(stderr, "error: --limit must be >= 0")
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

	writer := stdout
	if trimmedOut := strings.TrimSpace(*outPath); trimmedOut != "" {
		f, err := os.Create(trimmedOut)
		if err != nil {
			fmt.Fprintf(stderr, "error: create output file %q: %v\n", trimmedOut, err)
			return 1
		}
		defer f.Close()
		writer = f
	}

	ctx := context.Background()
	if kindVal == export.KindGeoDNS {
		samples, err := st.QueryGeoDNSSamples(ctx, store.GeoDNSFilter{
			Resolver: strings.TrimSpace(*resolver),
			Protocol: config.Protocol(strings.TrimSpace(*protocol)),
			Domain:   strings.TrimSpace(*domain),
			Since:    sinceTime,
			Until:    untilTime,
			Limit:    *limit,
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: query geodns samples: %v\n", err)
			return 1
		}
		if err := export.WriteGeoDNS(writer, fmtVal, samples); err != nil {
			fmt.Fprintf(stderr, "error: export geodns: %v\n", err)
			return 1
		}
		return 0
	}

	samples, err := st.QuerySamples(ctx, store.SampleFilter{
		Resolver:      strings.TrimSpace(*resolver),
		Protocol:      config.Protocol(strings.TrimSpace(*protocol)),
		DomainProfile: config.DomainProfile(strings.TrimSpace(*profile)),
		Since:         sinceTime,
		Until:         untilTime,
		Limit:         *limit,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: query samples: %v\n", err)
		return 1
	}
	if err := export.WriteSamples(writer, fmtVal, samples); err != nil {
		fmt.Fprintf(stderr, "error: export samples: %v\n", err)
		return 1
	}
	return 0
}
