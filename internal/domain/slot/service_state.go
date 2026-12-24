package slot

import (
	"errors"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// Taking a slot out of service (ADR-0052) moves its lifecycle Status from
// Active to UnderMaintenance and records the period (reason, since,
// optional expected return); returning it moves it back to Active. The
// period exists exactly when the status is UnderMaintenance. Retirement
// stays the one-way Decommission (ADR-0005), legal from both states. It
// lives in its own file because location_slot.go sits near the fleet's 300
// code-line cap.

var (
	// ErrAlreadyOutOfService is returned when a slot that is already
	// UnderMaintenance is taken out of service again.
	ErrAlreadyOutOfService = errors.New("location slot is already out of service")
	// ErrNotOutOfService is returned when an Active slot is returned to
	// service.
	ErrNotOutOfService = errors.New("location slot is not out of service")
)

// TakeOutOfService moves an Active slot to UnderMaintenance for reason,
// from now, optionally until expectedBackAt (strictly after now). Checks
// run in a fixed order: decommissioned, already out, reason, expected back.
func (s *LocationSlot) TakeOutOfService(reason shared.OutOfServiceReason, expectedBackAt *time.Time, now time.Time) error {
	switch s.status {
	case shared.Decommissioned:
		return ErrSlotDecommissioned
	case shared.UnderMaintenance:
		return ErrAlreadyOutOfService
	}
	if _, err := shared.ParseOutOfServiceReason(string(reason)); err != nil {
		return err
	}
	if expectedBackAt != nil && !expectedBackAt.After(now) {
		return shared.ErrExpectedBackNotAfterNow
	}
	period := shared.OutOfService{Reason: reason, Since: now, ExpectedBackAt: expectedBackAt}.Copy()
	s.status = shared.UnderMaintenance
	s.outOfService = &period
	return nil
}

// ReturnToService moves an UnderMaintenance slot back to Active and returns
// the period it ended (for the event). An Active slot answers
// ErrNotOutOfService, a Decommissioned one ErrSlotDecommissioned.
func (s *LocationSlot) ReturnToService() (shared.OutOfService, error) {
	switch s.status {
	case shared.Decommissioned:
		return shared.OutOfService{}, ErrSlotDecommissioned
	case shared.Active:
		return shared.OutOfService{}, ErrNotOutOfService
	}
	ended, _ := s.OutOfService()
	s.status = shared.Active
	s.outOfService = nil
	return ended, nil
}

// OutOfService returns a copy of the slot's out-of-service period and true
// when the slot is UnderMaintenance, else the zero period and false. A slot
// stored UnderMaintenance before periods were recorded reads as reason
// OTHER with an unknown (zero) since.
func (s *LocationSlot) OutOfService() (shared.OutOfService, bool) {
	if s.status != shared.UnderMaintenance {
		return shared.OutOfService{}, false
	}
	if s.outOfService == nil {
		return shared.OutOfService{Reason: shared.OutOfServiceOther}, true
	}
	return s.outOfService.Copy(), true
}

// WithPersistedOutOfService restores the period read from storage onto a
// rehydrated slot without re-running the invariants, exactly like
// RehydrateLocationSlot itself; nil means none was recorded. Persistence
// adapters only.
func (s *LocationSlot) WithPersistedOutOfService(period *shared.OutOfService) *LocationSlot {
	if period == nil {
		s.outOfService = nil
		return s
	}
	restored := period.Copy()
	s.outOfService = &restored
	return s
}
