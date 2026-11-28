package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
)

// Prober defines the probe operations executed by the daemon runner.
type Prober interface {
	RunCycle(ctx context.Context, resolvers []config.Resolver, domains []config.TargetDomain) ([]probe.ProbeSample, error)
	RunGeoDNSCycle(ctx context.Context, resolvers []config.Resolver, domains []config.TargetDomain, opts probe.GeoDNSOptions) ([]probe.GeoDNSSample, error)
	RunHTTPCycle(ctx context.Context, resolvers []config.Resolver, urls []string) ([]probe.HTTPSample, error)
	ResetTLSState()
}

// SampleStore defines the persistence operations required by the daemon runner.
type SampleStore interface {
	InsertBatch(ctx context.Context, samples []probe.ProbeSample) error
	InsertGeoDNSBatch(ctx context.Context, samples []probe.GeoDNSSample) error
	InsertHTTPBatch(ctx context.Context, samples []probe.HTTPSample) error
	PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// Options configures continuous daemon execution.
type Options struct {
	Config        config.Config
	GeoDNSEvery   int
	HTTPEvery     int
	ColdTLSEvery  int
	PruneInterval time.Duration
	Once          bool
	GeoDNSOptions probe.GeoDNSOptions
	LogOut        io.Writer
	Now           func() time.Time
}

// Runner orchestrates continuous probe cycles, GeoDNS checks, and retention pruning.
type Runner struct {
	prober Prober
	store  SampleStore
	opts   Options
	logOut io.Writer
	now    func() time.Time
}

// NewRunner creates a Runner with validated defaults.
func NewRunner(prober Prober, store SampleStore, opts Options) (*Runner, error) {
	if prober == nil {
		return nil, errors.New("prober must not be nil")
	}
	if store == nil {
		return nil, errors.New("store must not be nil")
	}
	if err := opts.Config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if opts.PruneInterval <= 0 {
		opts.PruneInterval = time.Hour
	}
	if opts.GeoDNSOptions.Port <= 0 {
		opts.GeoDNSOptions = probe.DefaultGeoDNSOptions()
	}
	logOut := opts.LogOut
	if logOut == nil {
		logOut = io.Discard
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	return &Runner{
		prober: prober,
		store:  store,
		opts:   opts,
		logOut: logOut,
		now:    nowFn,
	}, nil
}

// Run executes probe cycles on the configured interval until ctx is cancelled or Once completes.
func (r *Runner) Run(ctx context.Context) error {
	runStart := r.now()
	var cycle int
	var lastPrune time.Time

	if err := r.executeCycle(ctx, &cycle, &lastPrune); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	if r.opts.Once || ctx.Err() != nil {
		fmt.Fprintf(r.logOut, "run finished (cycles=%d duration=%s)\n", cycle, r.now().Sub(runStart).Round(time.Millisecond))
		return nil
	}

	ticker := time.NewTicker(r.opts.Config.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Fprintf(r.logOut, "run finished (cycles=%d duration=%s)\n", cycle, r.now().Sub(runStart).Round(time.Millisecond))
			return nil
		case <-ticker.C:
			if err := r.executeCycle(ctx, &cycle, &lastPrune); err != nil && !errors.Is(err, context.Canceled) {
				fmt.Fprintf(r.logOut, "cycle %d error: %v\n", cycle, err)
			}
		}
	}
}

func (r *Runner) executeCycle(ctx context.Context, cycle *int, lastPrune *time.Time) error {
	*cycle++
	c := *cycle
	cycleStart := r.now()

	fmt.Fprintf(r.logOut, "cycle %d starting (resolvers=%d domains=%d)\n", c, len(r.opts.Config.Resolvers), len(r.opts.Config.Domains))

	if r.opts.ColdTLSEvery > 0 && c > 1 && (c-1)%r.opts.ColdTLSEvery == 0 {
		r.prober.ResetTLSState()
	}

	if err := r.runDNSPhase(ctx, c); err != nil {
		return err
	}

	if r.opts.GeoDNSEvery > 0 && (c-1)%r.opts.GeoDNSEvery == 0 {
		if err := r.runGeoDNSPhase(ctx, c); err != nil {
			return err
		}
	}

	if r.opts.HTTPEvery > 0 && (c-1)%r.opts.HTTPEvery == 0 {
		if err := r.runHTTPPhase(ctx, c); err != nil {
			return err
		}
	}

	r.maybePrune(ctx, lastPrune)
	fmt.Fprintf(r.logOut, "cycle %d finished (duration=%s)\n", c, r.now().Sub(cycleStart).Round(time.Millisecond))
	return nil
}

func (r *Runner) runDNSPhase(ctx context.Context, cycle int) error {
	phaseStart := r.now()
	fmt.Fprintf(r.logOut, "cycle %d: dns probe starting (resolvers=%d domains=%d)\n", cycle, len(r.opts.Config.Resolvers), len(r.opts.Config.Domains))

	samples, err := r.prober.RunCycle(ctx, r.opts.Config.Resolvers, r.opts.Config.Domains)
	// INVARIANT: Persist partial samples collected before context cancellation so shutdown preserves completed measurements.
	if len(samples) > 0 {
		writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		insertErr := r.store.InsertBatch(writeCtx, samples)
		cancel()
		if insertErr != nil {
			return fmt.Errorf("insert probe batch: %w", insertErr)
		}
	}
	fmt.Fprintf(r.logOut, "cycle %d: dns probe finished (samples=%d duration=%s)\n", cycle, len(samples), r.now().Sub(phaseStart).Round(time.Millisecond))
	if err != nil {
		return fmt.Errorf("run probe cycle: %w", err)
	}
	return nil
}

func (r *Runner) runGeoDNSPhase(ctx context.Context, cycle int) error {
	phaseStart := r.now()
	fmt.Fprintf(r.logOut, "cycle %d: geodns probe starting (resolvers=%d domains=%d)\n", cycle, len(r.opts.Config.Resolvers), len(r.opts.Config.Domains))

	geoSamples, geoErr := r.prober.RunGeoDNSCycle(
		ctx,
		r.opts.Config.Resolvers,
		r.opts.Config.Domains,
		r.opts.GeoDNSOptions,
	)
	if len(geoSamples) > 0 {
		writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		insertErr := r.store.InsertGeoDNSBatch(writeCtx, geoSamples)
		cancel()
		if insertErr != nil {
			return fmt.Errorf("insert geodns batch: %w", insertErr)
		}
	}
	fmt.Fprintf(r.logOut, "cycle %d: geodns probe finished (samples=%d duration=%s)\n", cycle, len(geoSamples), r.now().Sub(phaseStart).Round(time.Millisecond))
	if geoErr != nil {
		return fmt.Errorf("run geodns cycle: %w", geoErr)
	}
	return nil
}

func (r *Runner) runHTTPPhase(ctx context.Context, cycle int) error {
	phaseStart := r.now()
	fmt.Fprintf(r.logOut, "cycle %d: http probe starting (resolvers=%d targets=%d)\n", cycle, len(r.opts.Config.Resolvers), len(r.opts.Config.HTTPTargets))

	httpSamples, httpErr := r.prober.RunHTTPCycle(
		ctx,
		r.opts.Config.Resolvers,
		r.opts.Config.HTTPTargets,
	)
	if len(httpSamples) > 0 {
		writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		insertErr := r.store.InsertHTTPBatch(writeCtx, httpSamples)
		cancel()
		if insertErr != nil {
			return fmt.Errorf("insert http batch: %w", insertErr)
		}
	}
	fmt.Fprintf(r.logOut, "cycle %d: http probe finished (samples=%d duration=%s)\n", cycle, len(httpSamples), r.now().Sub(phaseStart).Round(time.Millisecond))
	if httpErr != nil {
		return fmt.Errorf("run http cycle: %w", httpErr)
	}
	return nil
}

func (r *Runner) maybePrune(ctx context.Context, lastPrune *time.Time) {
	now := r.now().UTC()
	if !lastPrune.IsZero() && now.Sub(*lastPrune) < r.opts.PruneInterval {
		return
	}
	cutoff := now.AddDate(0, 0, -r.opts.Config.RetentionDays)
	pruned, err := r.store.PruneOlderThan(ctx, cutoff)
	if err != nil {
		fmt.Fprintf(r.logOut, "retention prune error: %v\n", err)
		return
	}
	*lastPrune = now
	if pruned > 0 {
		fmt.Fprintf(r.logOut, "pruned %d expired samples older than %s\n", pruned, cutoff.Format(time.RFC3339))
	}
}
