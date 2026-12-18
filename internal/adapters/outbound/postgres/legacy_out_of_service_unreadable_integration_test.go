//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestAnnounceLegacyOutOfService_AnUnreadableStoredCodeDoesNotBlockTheRest:
// a row stored UnderMaintenance whose code no longer parses (loaded by hand
// or by an older format) is skipped and reported, the cursor moves past
// it, and the valid legacy slots after it are still announced, in a pass
// that leaves nothing behind.
func TestAnnounceLegacyOutOfService_AnUnreadableStoredCodeDoesNotBlockTheRest(t *testing.T) {
	f := newOOSFixture(t)
	const valid = "WH1-STOR-AMB-A07-01-01-A"
	const unreadable = "AAA-NOT-A-LOCATION-CODE"
	seedLegacySlots(t, f, shared.UnderMaintenance, valid)
	if _, err := f.pool.Exec(f.ctx, `
		INSERT INTO location_slots
		SELECT (jsonb_populate_record(NULL::location_slots, to_jsonb(s) || jsonb_build_object('code', $2::text))).*
		FROM location_slots s WHERE s.code = $1`, valid, unreadable); err != nil {
		t.Fatalf("seed unreadable row: %v", err)
	}

	uc := newLegacyAnnouncer(f.pool)
	uc.Batch = 1 // the unreadable row fills a page of its own, so the cursor must move past it
	res, err := uc.Execute(context.Background())
	if err != nil {
		t.Fatalf("pass failed: %v", err)
	}
	if want := (usecases.LegacyOutOfServiceResult{Announced: 1, Unreadable: 1, FirstUnreadable: unreadable}); res != want {
		t.Fatalf("pass = %+v, want %+v", res, want)
	}
	if res.LeftBehind(err) {
		t.Fatal("an unreadable row is reported, not retried: the pass must not leave work behind")
	}
	rows := takenOutboxRows(t, f)
	if len(rows) != 1 || rows[0]["locationCode"] != valid {
		t.Fatalf("outbox = %+v, want one announcement for %s", rows, valid)
	}
}
