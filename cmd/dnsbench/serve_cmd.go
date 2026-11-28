package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/server"
	"github.com/ye-sandbox/dnsbench/internal/store"
)

func runServe(args []string, stdout, stderr io.Writer) int {
	defaultDB := strings.TrimSpace(os.Getenv("DNSBENCH_DB_PATH"))
	if defaultDB == "" {
		defaultDB = "./data/dnsbench.db"
	}
	defaultAddr := strings.TrimSpace(os.Getenv("DNSBENCH_HTTP_ADDR"))
	if defaultAddr == "" {
		defaultAddr = "127.0.0.1:8080"
	}

	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dbPath := fs.String("db", defaultDB, "Path to SQLite database file")
	addr := fs.String("addr", defaultAddr, "HTTP listen address")
	since := fs.Duration("since", 24*time.Hour, "Default dashboard lookback window")
	peakStart := fs.Int("peak-start", 18, "Peak window start hour (0-23)")
	peakEnd := fs.Int("peak-end", 23, "Peak window end hour (0-23)")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *since <= 0 {
		fmt.Fprintln(stderr, "error: --since must be positive")
		return 2
	}
	if *peakStart < 0 || *peakStart > 23 || *peakEnd < 0 || *peakEnd > 23 {
		fmt.Fprintln(stderr, "error: --peak-start and --peak-end must be between 0 and 23")
		return 2
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: open store %q: %v\n", *dbPath, err)
		return 1
	}
	defer st.Close()

	handler := server.NewHandler(st, server.Options{
		DefaultSince:  *since,
		PeakStartHour: *peakStart,
		PeakEndHour:   *peakEnd,
	})

	srv := &http.Server{
		Addr:              strings.TrimSpace(*addr),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		fmt.Fprintf(stdout, "dnsbench dashboard listening on http://%s\n", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(stderr, "error: http server: %v\n", err)
			return 1
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(stderr, "error: shutdown http server: %v\n", err)
			return 1
		}
	}
	return 0
}
