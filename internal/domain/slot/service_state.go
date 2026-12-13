package slot

import (
	"errors"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// The service state (ADR-0052) is a reversible fact SEPARATE from the
// lifecycle Status: an out-of-service slot is still Active (its code is
// still valid and resolves), it only takes no work for a while. Retirement
// stays the one-way Decommission (ADR-0005). It lives in its own file
// because location_slot.go sits near the fleet's 300 code-line cap.

var (
	// ErrSlotNotActive is returned when a slot whose lifecycle status is
	// not Active (the legacy UnderMaintenance state) is taken out of
	// service: only an Active slot takes work, so only an Active slot can
	// stop taking it.
	ErrSlotNotActive = errors.New("location slot is not active")
	// ErrAlreadyOutOfService is returned when a slot that is already out of
	// service is taken out of service again.
	ErrAlreadyOutOfService = errors.New("location slot is already out of service")
	// ErrNotOutOfService is returned when a slot that is in service is
	// returned to service.
	ErrNotOutOfService = errors.New("location slot is not out of service")
)

// TakeOutOfService records that the slot takes no work for a while, for
// reason, from now, optionally until expectedBackAt (strictly after now).
// Legal only on an Active slot that is in service. Checks run in a fixed
// order: decommissioned, not active, already out, reason, expected back.
func (s *LocationSlot) TakeOutOfService(reason shared.OutOfServiceReason, expectedBackAt *time.Time, now time.Time) error {
	if s.status == shared.Decommissioned {
		return ErrSlotDecommissioned
	}
	if s.status != shared.Active {
		return ErrSlotNotActive
	}
	if s.outOfService != nil {
		return ErrAlreadyOutOfService
	}
	if _, err := shared.ParseOutOfServiceReason(string(reason)); err != nil {
		return err
	}
	if expectedBackAt != nil && !expectedBackAt.After(now) {
		return shared.ErrExpectedBackNotAfterNow
	}
	record := shared.OutOfService{Reason: reason, Since: now, ExpectedBackAt: expectedBackAt}.Copy()
	s.outOfService = &record
	return nil
}

// ReturnToService ends the slot's out-of-service period and returns the
// record it ended (for the event). Legal only when the slot is out of
// service; a Decommissioned slot answers ErrSlotDecommissioned.
func (s *LocationSlot) ReturnToService() (shared.OutOfService, error) {
	if s.status == shared.Decommissioned {
		return shared.OutOfService{}, ErrSlotDecommissioned
	}
	if s.outOfService == nil {
		return shared.OutOfService{}, ErrNotOutOfService
	}
	ended := *s.outOfService
	s.outOfService = nil
	return ended, nil
}

// OutOfService returns a copy of the slot's out-of-service record and true,
// or the zero record and false when the slot is in service.
func (s *LocationSlot) OutOfService() (shared.OutOfService, bool) {
	if s.outOfService == nil {
		return shared.OutOfService{}, false
	}
	return s.outOfService.Copy(), true
}

// IsInService reports whether the slot carries no out-of-service record.
func (s *LocationSlot) IsInService() bool { return s.outOfService == nil }

// WithPersistedOutOfService restores the out-of-service record read from
// storage onto a rehydrated slot without re-running the invariants, exactly
// like RehydrateLocationSlot itself; nil means in service. Persistence
// adapters only.
func (s *LocationSlot) WithPersistedOutOfService(record *shared.OutOfService) *LocationSlot {
	if record == nil {
		s.outOfService = nil
		return s
	}
	restored := record.Copy()
	s.outOfService = &restored
	return s
}
