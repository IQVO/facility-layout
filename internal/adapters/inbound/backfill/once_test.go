package backfill_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/adapters/inbound/backfill"
	"github.com/claudioed/facility-layout/internal/application/usecases"
)

// scripted answers one result per pass, repeating the last one.
type scripted struct {
	results []usecases.LegacyOutOfServiceResult
	errs    []error
	passes  int
	cancel  func()
}

func (s *scripted) Execute(context.Context) (usecases.LegacyOutOfServiceResult, error) {
	i := min(s.passes, len(s.results)-1)
	s.passes++
	if s.cancel != nil {
		s.cancel()
	}
	return s.results[i], s.errs[i]
}

func run(t *testing.T, a backfill.Announcer, maxPasses int) string {
	t.Helper()
	var logs bytes.Buffer
	o := &backfill.Once{Announcer: a, RetryEvery: time.Millisecond, MaxPasses: maxPasses, Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	if err := o.Run(context.Background()); err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	return logs.String()
}

func TestOnceStopsAfterTheFirstCleanPass(t *testing.T) {
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Announced: 3}}, errs: []error{nil}}
	logs := run(t, a, 5)
	if a.passes != 1 || !strings.Contains(logs, "legacy out-of-service slots announced") || !strings.Contains(logs, "announced=3") {
		t.Fatalf("passes = %d, logs = %s", a.passes, logs)
	}
}

// TestOnceWarnsOnceAboutUnreadableCodesAndStops: unreadable stored codes
// do not trigger a retry; the clean pass logs its INFO and one WARN naming
// the count and the first code, stripped of CR/LF.
func TestOnceWarnsOnceAboutUnreadableCodesAndStops(t *testing.T) {
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Announced: 2, Unreadable: 3, FirstUnreadable: "BAD\nCODE"}}, errs: []error{nil}}
	logs := run(t, a, 5)
	if a.passes != 1 || strings.Count(logs, "level=WARN") != 1 || !strings.Contains(logs, "unreadable=3") || !strings.Contains(logs, "first=BADCODE") || strings.Contains(logs, "retrying") {
		t.Fatalf("passes = %d, logs = %s; want one pass, one WARN", a.passes, logs)
	}
}

// TestOnceTreatsSlotsThatNoLongerQualifyAsAClean: a pass whose only other
// outcome is slots that no longer qualify (another replica announced them
// first, or they were returned) is clean: one INFO, no WARN, no retry. That
// is the normal first boot of several replicas.
func TestOnceTreatsSlotsThatNoLongerQualifyAsAClean(t *testing.T) {
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Announced: 1, NoLongerQualifies: 4}}, errs: []error{nil}}
	logs := run(t, a, 5)
	if a.passes != 1 || strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "no_longer_qualifies=4") {
		t.Fatalf("passes = %d, logs = %s; want one clean INFO pass", a.passes, logs)
	}
}

func TestOnceRetriesUntilNothingIsLeftBehind(t *testing.T) {
	a := &scripted{
		results: []usecases.LegacyOutOfServiceResult{{Announced: 2, Conflicted: 1}, {Announced: 1}, {}},
		errs:    []error{nil, errors.New("conn\nreset"), nil},
	}
	logs := run(t, a, 5)
	if a.passes != 3 {
		t.Fatalf("passes = %d, want 3 (skipped, failed, clean)", a.passes)
	}
	if strings.Count(logs, "retrying") != 2 || !strings.Contains(logs, "connreset") {
		t.Fatalf("want two retry warnings with the error stripped of CR/LF, logs = %s", logs)
	}
}

func TestOnceGivesUpAfterMaxPasses(t *testing.T) {
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Conflicted: 1}}, errs: []error{errors.New("boom")}}
	logs := run(t, a, 3)
	if a.passes != 3 || !strings.Contains(logs, "level=ERROR") || !strings.Contains(logs, "the next start retries") {
		t.Fatalf("passes = %d, logs = %s", a.passes, logs)
	}
}

func TestOnceDefaultsBoundThePasses(t *testing.T) {
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Conflicted: 1}}, errs: []error{nil}}
	o := &backfill.Once{Announcer: a, RetryEvery: time.Millisecond}
	if err := o.Run(context.Background()); err != nil || a.passes != backfill.DefaultMaxPasses {
		t.Fatalf("Run = %v after %d passes, want nil after %d", err, a.passes, backfill.DefaultMaxPasses)
	}
}

func TestOnceStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Conflicted: 1}}, errs: []error{context.Canceled}, cancel: cancel}
	o := &backfill.Once{Announcer: a, RetryEvery: time.Hour, MaxPasses: 5}
	if err := o.Run(ctx); err != nil || a.passes != 1 {
		t.Fatalf("Run = %v after %d passes, want nil after 1", err, a.passes)
	}
}

func TestOnceStopsWhileWaitingWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	a := &scripted{results: []usecases.LegacyOutOfServiceResult{{Conflicted: 1}}, errs: []error{nil}}
	o := &backfill.Once{Announcer: a, RetryEvery: time.Hour, MaxPasses: 5}
	start := time.Now()
	if err := o.Run(ctx); err != nil || a.passes != 1 || time.Since(start) > 10*time.Second {
		t.Fatalf("Run = %v after %d passes in %v", err, a.passes, time.Since(start))
	}
}
