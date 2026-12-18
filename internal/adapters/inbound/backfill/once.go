// Package backfill is the inbound adapter that runs a one-shot backfill at
// boot: the announcement of slots stored under maintenance before
// out-of-service periods were recorded (ADR-0053). It runs the use case
// until one pass completes with nothing left, then stops.
package backfill

import (
	"context"
	"log/slog"
	"time"

	"github.com/claudioed/facility-layout/internal/application/usecases"
)

const (
	// DefaultRetryEvery is the wait between two passes when a pass left work
	// behind (a failure, or a slot another writer changed first).
	DefaultRetryEvery = 30 * time.Second
	// DefaultMaxPasses bounds the passes of one process; what is still left
	// after them is picked up by the next start.
	DefaultMaxPasses = 10
)

// Announcer is the use case the runner drives.
type Announcer interface {
	Execute(ctx context.Context) (usecases.LegacyOutOfServiceResult, error)
}

// Once runs an Announcer until a pass leaves no work behind (no failure, no
// slot that still qualifies after a version conflict), at most MaxPasses
// times, RetryEvery apart.
type Once struct {
	Announcer  Announcer
	RetryEvery time.Duration
	MaxPasses  int
	Logger     *slog.Logger
}

// Run passes immediately, then again after RetryEvery while a pass left work
// behind, until a pass is clean, MaxPasses ran, or ctx ends. It never
// returns a non-nil error: the service keeps serving whatever the backfill
// does, and a failed pass is logged.
func (o *Once) Run(ctx context.Context) error {
	logger := o.Logger
	if logger == nil {
		logger = slog.Default()
	}
	retryEvery := o.RetryEvery
	if retryEvery <= 0 {
		retryEvery = DefaultRetryEvery
	}
	maxPasses := o.MaxPasses
	if maxPasses <= 0 {
		maxPasses = DefaultMaxPasses
	}
	for pass := 1; ; pass++ {
		res, err := o.Announcer.Execute(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if !res.LeftBehind(err) {
			logger.Info("legacy out-of-service slots announced",
				"announced", res.Announced, "no_longer_qualifies", res.NoLongerQualifies, "pass", pass)
			if res.Unreadable > 0 {
				logger.Warn("legacy out-of-service slots with an unreadable stored code were skipped",
					"unreadable", res.Unreadable, "first", sanitizeLog(res.FirstUnreadable))
			}
			return nil
		}
		if pass >= maxPasses {
			logger.Error("legacy out-of-service announcement left slots behind; the next start retries",
				"error", sanitizeErr(err), "announced", res.Announced, "conflicted", res.Conflicted, "passes", pass)
			return nil
		}
		logger.Warn("legacy out-of-service announcement pass left slots behind; retrying",
			"error", sanitizeErr(err), "announced", res.Announced, "conflicted", res.Conflicted, "pass", pass)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(retryEvery):
		}
	}
}
