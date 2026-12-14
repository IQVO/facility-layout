package slot_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

var serviceNow = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func rehydratedWithStatus(t *testing.T, status shared.Status) *slot.LocationSlot {
	t.Helper()
	s := newActiveSlot(t)
	return slot.RehydrateLocationSlot(s.Code(), s.LocationType(), s.Role(), s.Functional(), s.Capacity(),
		status, s.Position(), s.Dimensions(), s.PickSequence(), 1)
}

func TestNewLocationSlotIsNotOutOfService(t *testing.T) {
	if _, out := newActiveSlot(t).OutOfService(); out {
		t.Fatal("a new slot must not be out of service")
	}
}

func TestTakeOutOfServiceMovesActiveToUnderMaintenance(t *testing.T) {
	s := newActiveSlot(t)
	back := serviceNow.Add(48 * time.Hour)
	if err := s.TakeOutOfService(shared.OutOfServiceRepair, &back, serviceNow); err != nil {
		t.Fatalf("TakeOutOfService: %v", err)
	}
	if s.Status() != shared.UnderMaintenance {
		t.Fatalf("status = %s, want UnderMaintenance", s.Status())
	}
	if s.IsActive() {
		t.Fatal("an out-of-service slot is not Active")
	}
	got, out := s.OutOfService()
	if !out || got.Reason != shared.OutOfServiceRepair || !got.Since.Equal(serviceNow) {
		t.Fatalf("period = %+v, out = %v", got, out)
	}
	if got.ExpectedBackAt == nil || !got.ExpectedBackAt.Equal(back) {
		t.Fatalf("expectedBackAt = %v, want %v", got.ExpectedBackAt, back)
	}
}

func TestTakeOutOfServiceWithoutExpectedBack(t *testing.T) {
	s := newActiveSlot(t)
	if err := s.TakeOutOfService(shared.OutOfServiceCleaning, nil, serviceNow); err != nil {
		t.Fatalf("TakeOutOfService: %v", err)
	}
	if got, _ := s.OutOfService(); got.ExpectedBackAt != nil {
		t.Fatalf("expectedBackAt must stay unset, got %v", got.ExpectedBackAt)
	}
}

func TestTakeOutOfServiceRefusals(t *testing.T) {
	at := serviceNow
	before := serviceNow.Add(-time.Second)
	tests := []struct {
		name    string
		slot    func(t *testing.T) *slot.LocationSlot
		reason  shared.OutOfServiceReason
		back    *time.Time
		wantErr error
	}{
		{"decommissioned slot", func(t *testing.T) *slot.LocationSlot {
			s := newActiveSlot(t)
			if err := s.Decommission(); err != nil {
				t.Fatal(err)
			}
			return s
		}, shared.OutOfServiceRepair, nil, slot.ErrSlotDecommissioned},
		{"already out of service", func(t *testing.T) *slot.LocationSlot {
			s := newActiveSlot(t)
			if err := s.TakeOutOfService(shared.OutOfServiceDamage, nil, serviceNow); err != nil {
				t.Fatal(err)
			}
			return s
		}, shared.OutOfServiceRepair, nil, slot.ErrAlreadyOutOfService},
		{"persisted UnderMaintenance with no period", func(t *testing.T) *slot.LocationSlot {
			return rehydratedWithStatus(t, shared.UnderMaintenance)
		}, shared.OutOfServiceRepair, nil, slot.ErrAlreadyOutOfService},
		{"unknown reason", newActiveSlot, "BROKEN", nil, shared.ErrUnknownOutOfServiceReason},
		{"empty reason", newActiveSlot, "", nil, shared.ErrUnknownOutOfServiceReason},
		{"expected back exactly now", newActiveSlot, shared.OutOfServiceRepair, &at, shared.ErrExpectedBackNotAfterNow},
		{"expected back in the past", newActiveSlot, shared.OutOfServiceRepair, &before, shared.ErrExpectedBackNotAfterNow},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.slot(t)
			status := s.Status()
			was, wasOut := s.OutOfService()
			err := s.TakeOutOfService(tc.reason, tc.back, serviceNow)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			now, out := s.OutOfService()
			if s.Status() != status || out != wasOut || now.Reason != was.Reason {
				t.Fatal("a refused command must not change the slot")
			}
		})
	}
}

func TestEveryReasonIsAccepted(t *testing.T) {
	for _, reason := range shared.OutOfServiceReasons() {
		if err := newActiveSlot(t).TakeOutOfService(reason, nil, serviceNow); err != nil {
			t.Fatalf("%s: %v", reason, err)
		}
	}
}

func TestReturnToServiceMovesBackToActiveAndReturnsThePeriod(t *testing.T) {
	s := newActiveSlot(t)
	if err := s.TakeOutOfService(shared.OutOfServiceInspection, nil, serviceNow); err != nil {
		t.Fatal(err)
	}
	was, err := s.ReturnToService()
	if err != nil {
		t.Fatalf("ReturnToService: %v", err)
	}
	if was.Reason != shared.OutOfServiceInspection || !was.Since.Equal(serviceNow) {
		t.Fatalf("returned period = %+v", was)
	}
	if s.Status() != shared.Active {
		t.Fatalf("status = %s, want Active", s.Status())
	}
	if _, out := s.OutOfService(); out {
		t.Fatal("the period must be cleared")
	}
	// The cycle repeats: a returned slot can be taken out again.
	if err := s.TakeOutOfService(shared.OutOfServiceOther, nil, serviceNow); err != nil {
		t.Fatalf("second TakeOutOfService: %v", err)
	}
}

func TestReturnToServiceOfAPersistedUnderMaintenanceSlotWithNoPeriod(t *testing.T) {
	s := rehydratedWithStatus(t, shared.UnderMaintenance)
	got, out := s.OutOfService()
	if !out || got.Reason != shared.OutOfServiceOther || !got.Since.IsZero() || got.ExpectedBackAt != nil {
		t.Fatalf("a period-less UnderMaintenance slot reads as OTHER since unknown, got %+v, %v", got, out)
	}
	was, err := s.ReturnToService()
	if err != nil {
		t.Fatalf("ReturnToService: %v", err)
	}
	if was.Reason != shared.OutOfServiceOther || !was.Since.IsZero() || s.Status() != shared.Active {
		t.Fatalf("returned %+v, status %s", was, s.Status())
	}
}

func TestReturnToServiceRefusedWhenActive(t *testing.T) {
	if _, err := newActiveSlot(t).ReturnToService(); !errors.Is(err, slot.ErrNotOutOfService) {
		t.Fatalf("err = %v, want ErrNotOutOfService", err)
	}
}

func TestReturnToServiceRefusedOnDecommissionedSlot(t *testing.T) {
	s := newActiveSlot(t)
	if err := s.Decommission(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReturnToService(); !errors.Is(err, slot.ErrSlotDecommissioned) {
		t.Fatalf("err = %v, want ErrSlotDecommissioned", err)
	}
	if s.Status() != shared.Decommissioned {
		t.Fatal("decommission stays one-way")
	}
}

func TestDecommissionOfAnOutOfServiceSlotClearsThePeriod(t *testing.T) {
	s := newActiveSlot(t)
	if err := s.TakeOutOfService(shared.OutOfServiceDamage, nil, serviceNow); err != nil {
		t.Fatal(err)
	}
	if err := s.Decommission(); err != nil {
		t.Fatalf("Decommission: %v", err)
	}
	if _, out := s.OutOfService(); out {
		t.Fatal("decommission must clear the period")
	}
	if s.Status() != shared.Decommissioned {
		t.Fatalf("status = %s", s.Status())
	}
}

func TestWithPersistedOutOfServiceRestoresWithoutValidation(t *testing.T) {
	s := rehydratedWithStatus(t, shared.UnderMaintenance)
	rec := shared.OutOfService{Reason: shared.OutOfServiceRepair, Since: serviceNow}
	s.WithPersistedOutOfService(&rec)
	got, out := s.OutOfService()
	if !out || got.Reason != shared.OutOfServiceRepair || !got.Since.Equal(serviceNow) {
		t.Fatalf("restored = %+v, %v", got, out)
	}
	s.WithPersistedOutOfService(nil)
	if got, _ := s.OutOfService(); got.Reason != shared.OutOfServiceOther {
		t.Fatalf("nil period on UnderMaintenance reads OTHER, got %q", got.Reason)
	}
}

func TestOutOfServicePeriodIsACopy(t *testing.T) {
	s := newActiveSlot(t)
	back := serviceNow.Add(time.Hour)
	if err := s.TakeOutOfService(shared.OutOfServiceRepair, &back, serviceNow); err != nil {
		t.Fatal(err)
	}
	back = back.Add(time.Hour)
	got, _ := s.OutOfService()
	if !got.ExpectedBackAt.Equal(serviceNow.Add(time.Hour)) {
		t.Fatal("the slot must not alias the caller's expectedBackAt")
	}
	*got.ExpectedBackAt = time.Time{}
	again, _ := s.OutOfService()
	if again.ExpectedBackAt.IsZero() {
		t.Fatal("OutOfService must not expose the slot's own period")
	}
}
