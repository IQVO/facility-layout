package slot

import (
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// RecordLegacyOutOfServicePeriod gives a slot stored UnderMaintenance before
// out-of-service periods were recorded (ADR-0052, ADR-0053) the period it
// was missing: reason OTHER, the given start, no expected return. It reports
// whether it recorded one; an Active or Decommissioned slot, or one whose
// period is already recorded, is left as it is and answers false, so running
// it twice records (and announces) nothing the second time.
func (s *LocationSlot) RecordLegacyOutOfServicePeriod(since time.Time) bool {
	if s.status != shared.UnderMaintenance {
		return false
	}
	if s.outOfService != nil {
		return false
	}
	s.outOfService = &shared.OutOfService{Reason: shared.OutOfServiceOther, Since: since}
	return true
}
