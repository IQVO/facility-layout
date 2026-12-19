package shared_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestOutOfServiceCopyProp (class B, a law): Copy returns an equal period that shares no state with the
// original: with no expected return it stays nil, and with one, changing the copy's instant never changes the
// original's (the aggregate hands out copies so a caller cannot edit its period).
func TestOutOfServiceCopyProp(t *testing.T) {
	base := time.Date(2026, 10, 8, 14, 0, 0, 0, time.UTC)
	rapid.Check(t, func(t *rapid.T) {
		since := base.Add(time.Duration(rapid.IntRange(0, 1000).Draw(t, "sinceMinutes")) * time.Minute)
		reason := rapid.SampledFrom([]shared.OutOfServiceReason{"REPAIR", "CLEANING", "DAMAGE", "INSPECTION", "OTHER"}).Draw(t, "reason")
		period := shared.OutOfService{Reason: reason, Since: since}
		if rapid.Bool().Draw(t, "withBack") {
			back := since.Add(time.Duration(rapid.IntRange(1, 100).Draw(t, "backHours")) * time.Hour)
			period.ExpectedBackAt = &back
		}
		c := period.Copy()
		if c.Reason != period.Reason || !c.Since.Equal(period.Since) || (c.ExpectedBackAt == nil) != (period.ExpectedBackAt == nil) {
			t.Fatalf("Copy() = %+v, want an equal period to %+v", c, period)
		}
		if period.ExpectedBackAt == nil {
			return
		}
		want := *period.ExpectedBackAt
		if c.ExpectedBackAt == period.ExpectedBackAt || !c.ExpectedBackAt.Equal(want) {
			t.Fatalf("Copy() shares or changes the expected-back instant: %v (original %v)", c.ExpectedBackAt, want)
		}
		*c.ExpectedBackAt = c.ExpectedBackAt.Add(time.Hour)
		if !period.ExpectedBackAt.Equal(want) {
			t.Fatalf("editing the copy moved the original's expected-back from %v to %v", want, *period.ExpectedBackAt)
		}
	})
}
