package postgres

import (
	"context"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// The out-of-service period columns (ADR-0052, migration 0016). Kept apart
// from slot_repo.go, which sits near the fleet's 300 code-line cap.

// outOfServiceColumns holds the three nullable period columns of one row.
type outOfServiceColumns struct {
	reason         *string
	since          *time.Time
	expectedBackAt *time.Time
}

// periodColumns maps the slot's recorded period to its columns: all NULL
// when the slot is not out of service. A slot stored UnderMaintenance with
// no period (reason OTHER, unknown start) also writes NULLs, so it keeps
// reading back exactly as it was.
func periodColumns(s *slot.LocationSlot) outOfServiceColumns {
	period, out := s.OutOfService()
	if !out || period.Since.IsZero() {
		return outOfServiceColumns{}
	}
	reason := string(period.Reason)
	since := period.Since
	return outOfServiceColumns{reason: &reason, since: &since, expectedBackAt: period.ExpectedBackAt}
}

// restorePeriod puts the period read from its nullable columns back on a
// rehydrated slot; a NULL reason means none was recorded.
func restorePeriod(s *slot.LocationSlot, cols outOfServiceColumns) error {
	if cols.reason == nil || cols.since == nil {
		s.WithPersistedOutOfService(nil)
		return nil
	}
	reason, err := shared.ParseOutOfServiceReason(*cols.reason)
	if err != nil {
		return err
	}
	period := shared.OutOfService{Reason: reason, Since: cols.since.UTC(), ExpectedBackAt: utcOrNil(cols.expectedBackAt)}
	s.WithPersistedOutOfService(&period)
	return nil
}

func utcOrNil(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	utc := at.UTC()
	return &utc
}

// listLegacyOutOfServiceSQL is the candidate query of the boot backfill.
const listLegacyOutOfServiceSQL = `
		SELECT code FROM location_slots
		WHERE status = 'UnderMaintenance' AND out_of_service_reason IS NULL AND code > $1
		ORDER BY code
		LIMIT $2`

// ListLegacyOutOfService implements ports.LegacyOutOfServiceSource
// (ADR-0053): rows stored UnderMaintenance with no recorded period, ordered
// by code, strictly after afterCode, at most limit of them.
func (r *SlotRepo) ListLegacyOutOfService(ctx context.Context, afterCode string, limit int) ([]shared.LocationCode, error) {
	rows, err := querierFrom(ctx, r.pool).Query(ctx, listLegacyOutOfServiceSQL, afterCode, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	codes := make([]shared.LocationCode, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		code, err := shared.ParseLocationCode(raw)
		if err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}
