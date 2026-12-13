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

func TestNewLocationSlotIsInService(t *testing.T) {
	s := newActiveSlot(t)
	if !s.IsInService() {
		t.Fatal("a new slot must be in service")
	}
	if _, out := s.OutOfService(); out {
		t.Fatal("a new slot must carry no out-of-service record")
	}
}

func TestTakeOutOfServiceRecordsReasonSinceAndExpectedBack(t *testing.T) {
	s := newActiveSlot(t)
	back := serviceNow.Add(48 * time.Hour)
	if err := s.TakeOutOfService(shared.OutOfServiceRepair, &back, serviceNow); err != nil {
		t.Fatalf("TakeOutOfService: %v", err)
	}
	got, out := s.OutOfService()
	if !out || s.IsInService() {
		t.Fatal("slot must be out of service")
	}
	if got.Reason != shared.OutOfServiceRepair || !got.Since.Equal(serviceNow) {
		t.Fatalf("record = %+v", got)
	}
	if got.ExpectedBackAt == nil || !got.ExpectedBackAt.Equal(back) {
		t.Fatalf("expectedBackAt = %v, want %v", got.ExpectedBackAt, back)
	}
	if s.Status() != shared.Active {
		t.Fatalf("the lifecycle status must stay Active, got %s", s.Status())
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
		{"legacy UnderMaintenance slot is not Active", func(t *testing.T) *slot.LocationSlot {
			return rehydratedWithStatus(t, shared.UnderMaintenance)
		}, shared.OutOfServiceRepair, nil, slot.ErrSlotNotActive},
		{"already out of service", func(t *testing.T) *slot.LocationSlot {
			s := newActiveSlot(t)
			if err := s.TakeOutOfService(shared.OutOfServiceDamage, nil, serviceNow); err != nil {
				t.Fatal(err)
			}
			return s
		}, shared.OutOfServiceRepair, nil, slot.ErrAlreadyOutOfService},
		{"unknown reason", newActiveSlot, "BROKEN", nil, shared.ErrUnknownOutOfServiceReason},
		{"empty reason", newActiveSlot, "", nil, shared.ErrUnknownOutOfServiceReason},
		{"expected back exactly now", newActiveSlot, shared.OutOfServiceRepair, &at, shared.ErrExpectedBackNotAfterNow},
		{"expected back in the past", newActiveSlot, shared.OutOfServiceRepair, &before, shared.ErrExpectedBackNotAfterNow},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.slot(t)
			_, wasOut := s.OutOfService()
			err := s.TakeOutOfService(tc.reason, tc.back, serviceNow)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if _, out := s.OutOfService(); out != wasOut {
				t.Fatal("a refused command must not change the service state")
			}
		})
	}
}

func TestEveryReasonIsAccepted(t *testing.T) {
	for _, reason := range []shared.OutOfServiceReason{shared.OutOfServiceRepair, shared.OutOfServiceCleaning,
		shared.OutOfServiceDamage, shared.OutOfServiceInspection, shared.OutOfServiceOther} {
		if err := newActiveSlot(t).TakeOutOfService(reason, nil, serviceNow); err != nil {
			t.Fatalf("%s: %v", reason, err)
		}
	}
}

func TestReturnToServiceClearsTheRecordAndReturnsIt(t *testing.T) {
	s := newActiveSlot(t)
	if err := s.TakeOutOfService(shared.OutOfServiceInspection, nil, serviceNow); err != nil {
		t.Fatal(err)
	}
	was, err := s.ReturnToService()
	if err != nil {
		t.Fatalf("ReturnToService: %v", err)
	}
	if was.Reason != shared.OutOfServiceInspection || !was.Since.Equal(serviceNow) {
		t.Fatalf("returned record = %+v", was)
	}
	if !s.IsInService() {
		t.Fatal("slot must be back in service")
	}
	// The cycle repeats: a returned slot can be taken out again.
	if err := s.TakeOutOfService(shared.OutOfServiceOther, nil, serviceNow); err != nil {
		t.Fatalf("second TakeOutOfService: %v", err)
	}
}

func TestReturnToServiceRefusedWhenInService(t *testing.T) {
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
}

func TestDecommissionOfAnOutOfServiceSlotClearsTheRecord(t *testing.T) {
	s := newActiveSlot(t)
	if err := s.TakeOutOfService(shared.OutOfServiceDamage, nil, serviceNow); err != nil {
		t.Fatal(err)
	}
	if err := s.Decommission(); err != nil {
		t.Fatalf("Decommission: %v", err)
	}
	if _, out := s.OutOfService(); out {
		t.Fatal("decommission must clear the out-of-service record")
	}
	if s.Status() != shared.Decommissioned {
		t.Fatalf("status = %s", s.Status())
	}
}

func TestWithPersistedOutOfServiceRestoresWithoutValidation(t *testing.T) {
	s := rehydratedWithStatus(t, shared.Active)
	rec := shared.OutOfService{Reason: shared.OutOfServiceRepair, Since: serviceNow}
	s.WithPersistedOutOfService(&rec)
	got, out := s.OutOfService()
	if !out || got.Reason != shared.OutOfServiceRepair {
		t.Fatalf("restored = %+v, %v", got, out)
	}
	s.WithPersistedOutOfService(nil)
	if !s.IsInService() {
		t.Fatal("nil restores in service")
	}
}

func TestOutOfServiceRecordIsACopy(t *testing.T) {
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
		t.Fatal("OutOfService must not expose the slot's own record")
	}
}
