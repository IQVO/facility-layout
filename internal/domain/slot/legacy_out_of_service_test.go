package slot_test

import (
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// A slot stored UnderMaintenance before periods were recorded gets the
// period it was missing (reason OTHER, the given start, no expected return)
// exactly once; every other slot is left as it is.
func TestRecordLegacyOutOfServicePeriodOnALegacySlot(t *testing.T) {
	s := rehydratedWithStatus(t, shared.UnderMaintenance)
	since := serviceNow.Add(-time.Hour)
	if !s.RecordLegacyOutOfServicePeriod(since) {
		t.Fatal("a legacy UnderMaintenance slot must take the period")
	}
	got, out := s.OutOfService()
	if !out || got.Reason != shared.OutOfServiceOther || !got.Since.Equal(since) || got.ExpectedBackAt != nil {
		t.Fatalf("period = %+v, out = %v, want OTHER since %v with no expected return", got, out, since)
	}
	if s.Status() != shared.UnderMaintenance {
		t.Fatalf("status = %s, want UnderMaintenance", s.Status())
	}
	if s.RecordLegacyOutOfServicePeriod(serviceNow) {
		t.Fatal("a second record must be refused: the period is already recorded")
	}
	if again, _ := s.OutOfService(); !again.Since.Equal(since) {
		t.Fatalf("the refused second record moved since to %v", again.Since)
	}
}

func TestRecordLegacyOutOfServicePeriodLeavesOtherSlotsAlone(t *testing.T) {
	recorded := newActiveSlot(t)
	if err := recorded.TakeOutOfService(shared.OutOfServiceRepair, nil, serviceNow); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		status shared.Status
		period bool
	}{
		"active":         {status: shared.Active},
		"decommissioned": {status: shared.Decommissioned},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := rehydratedWithStatus(t, tc.status)
			if s.RecordLegacyOutOfServicePeriod(serviceNow) {
				t.Fatalf("a %s slot must not take a period", name)
			}
			if _, out := s.OutOfService(); out != tc.period || s.Status() != tc.status {
				t.Fatalf("slot changed: status %s, out %v", s.Status(), out)
			}
		})
	}
	t.Run("period already recorded", func(t *testing.T) {
		if recorded.RecordLegacyOutOfServicePeriod(serviceNow.Add(time.Hour)) {
			t.Fatal("a slot taken out of service with a period must not take another")
		}
		if got, _ := recorded.OutOfService(); got.Reason != shared.OutOfServiceRepair || !got.Since.Equal(serviceNow) {
			t.Fatalf("the recorded period changed: %+v", got)
		}
	})
}
