package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/daemon"
	"github.com/ye-sandbox/dnsbench/internal/probe"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

func runDaemon(args []string, stdout, stderr io.Writer) int {
	cfg, err := config.DefaultConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}

	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dbPath := fs.String("db", cfg.DBPath, "Path to SQLite database file")
	interval := fs.Duration("interval", cfg.Interval, "Interval between probe cycles")
	timeout := fs.Duration("timeout", cfg.Timeout, "Per-query timeout")
	retentionDays := fs.Int("retention-days", cfg.RetentionDays, "Days to retain raw samples")
	stagger := fs.Duration("stagger", cfg.StaggerSpacing, "Delay between queries in a cycle")
	ispResolver := fs.String("isp-resolver", "", "Optional custom ISP resolver IP or host:port")
	resolversFile := fs.String("resolvers-file", "", "Optional JSON file defining custom resolvers (replaces defaults)")
	var customResolvers stringSliceFlag
	fs.Var(&customResolvers, "resolver", "Custom resolver in [name=]ip[:port] or [name=]https://... format (repeatable)")
	geoDNSEvery := fs.Int("geodns-every", 10, "Run GeoDNS route probe every N cycles (0 disables)")
	httpEvery := fs.Int("http-every", 10, "Run HTTP end-to-end probe every N cycles (0 disables)")
	coldTLSEvery := fs.Int("cold-tls-every", 10, "Reset TLS connections every N cycles (0 disables)")
	once := fs.Bool("once", false, "Run a single probe cycle and exit")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg.DBPath = strings.TrimSpace(*dbPath)
	cfg.Interval = *interval
	cfg.Timeout = *timeout
	cfg.RetentionDays = *retentionDays
	cfg.StaggerSpacing = *stagger

	if rawFile := strings.TrimSpace(*resolversFile); rawFile != "" {
		loaded, err := config.LoadResolversFile(rawFile)
		if err != nil {
			fmt.Fprintf(stderr, "error: invalid --resolvers-file %q: %v\n", rawFile, err)
			return 2
		}
		cfg.Resolvers = loaded
	}

	for _, spec := range customResolvers {
		r, err := config.ParseCustomResolverSpec(spec)
		if err != nil {
			fmt.Fprintf(stderr, "error: invalid --resolver %q: %v\n", spec, err)
			return 2
		}
		cfg.Resolvers = config.ReplaceOrAppendResolver(cfg.Resolvers, r)
	}

	if rawISP := strings.TrimSpace(*ispResolver); rawISP != "" {
		r, err := config.ParseCustomResolver("isp", rawISP)
		if err != nil {
			fmt.Fprintf(stderr, "error: invalid --isp-resolver %q: %v\n", rawISP, err)
			return 2
		}
		cfg.Resolvers = config.ReplaceOrAppendResolver(cfg.Resolvers, r)
	}

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "error: invalid configuration: %v\n", err)
		return 2
	}
	if *geoDNSEvery < 0 || *httpEvery < 0 || *coldTLSEvery < 0 {
		fmt.Fprintln(stderr, "error: --geodns-every, --http-every, and --cold-tls-every must be >= 0")
		return 2
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: open store %q: %v\n", cfg.DBPath, err)
		return 1
	}
	defer st.Close()

	prober := probe.NewProber(probe.Options{
		Timeout:        cfg.Timeout,
		StaggerSpacing: cfg.StaggerSpacing,
	})
	defer prober.Close()

	runner, err := daemon.NewRunner(prober, st, daemon.Options{
		Config:        cfg,
		GeoDNSEvery:   *geoDNSEvery,
		HTTPEvery:     *httpEvery,
		ColdTLSEvery:  *coldTLSEvery,
		Once:          *once,
		GeoDNSOptions: probe.DefaultGeoDNSOptions(),
		LogOut:        stdout,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: init daemon: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(stdout, "dnsbench daemon starting (db=%s interval=%s resolvers=%d)\n", cfg.DBPath, cfg.Interval, len(cfg.Resolvers))
	if err := runner.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "error: daemon failed: %v\n", err)
		return 1
	}
	return 0
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}
