package usecases

import (
	"context"
	"time"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// TakeLocationOutOfService records that an existing coded slot (a storage
// location, a dock door, any functional location) takes no work for a
// while (ADR-0052). The slot stays Active; ReturnLocationToService ends the
// period. Retirement stays DecommissionLocationSlot (one-way, ADR-0005).
type TakeLocationOutOfService struct {
	Slots  ports.SlotRepo
	Events ports.EventPublisher
	Clock  ports.Clock
	// UnitOfWork brackets Save + Publish atomically (ADR-0018, optional).
	UnitOfWork ports.UnitOfWork
}

// Execute validates reason, takes the slot out of service from now and
// publishes LocationSlotTakenOutOfService. An unknown reason is
// shared.ErrUnknownOutOfServiceReason (checked before the slot is read); a
// missing slot ErrLocationSlotNotFound; the domain refusals are
// slot.ErrSlotDecommissioned, slot.ErrSlotNotActive,
// slot.ErrAlreadyOutOfService and shared.ErrExpectedBackNotAfterNow.
func (uc *TakeLocationOutOfService) Execute(ctx context.Context, code shared.LocationCode, reason string, expectedBackAt *time.Time) (*slot.LocationSlot, error) {
	parsed, err := shared.ParseOutOfServiceReason(reason)
	if err != nil {
		return nil, err
	}
	s, err := findSlot(ctx, uc.Slots, code)
	if err != nil {
		return nil, err
	}
	now := uc.Clock.Now()
	if err := s.TakeOutOfService(parsed, expectedBackAt, now); err != nil {
		return nil, err
	}
	record, _ := s.OutOfService()
	err = atomically(ctx, uc.UnitOfWork, func(ctx context.Context) error {
		if err := uc.Slots.Save(ctx, s); err != nil {
			return err
		}
		return uc.Events.Publish(ctx, shared.NewLocationSlotTakenOutOfService(now, s.Code(), record))
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// ReturnLocationToService ends an out-of-service period on a coded slot
// (ADR-0052).
type ReturnLocationToService struct {
	Slots  ports.SlotRepo
	Events ports.EventPublisher
	Clock  ports.Clock
	// UnitOfWork brackets Save + Publish atomically (ADR-0018, optional).
	UnitOfWork ports.UnitOfWork
}

// Execute returns the slot to service and publishes
// LocationSlotReturnedToService. A missing slot is ErrLocationSlotNotFound;
// a slot in service slot.ErrNotOutOfService; a retired slot
// slot.ErrSlotDecommissioned.
func (uc *ReturnLocationToService) Execute(ctx context.Context, code shared.LocationCode) (*slot.LocationSlot, error) {
	s, err := findSlot(ctx, uc.Slots, code)
	if err != nil {
		return nil, err
	}
	ended, err := s.ReturnToService()
	if err != nil {
		return nil, err
	}
	err = atomically(ctx, uc.UnitOfWork, func(ctx context.Context) error {
		if err := uc.Slots.Save(ctx, s); err != nil {
			return err
		}
		return uc.Events.Publish(ctx, shared.NewLocationSlotReturnedToService(uc.Clock.Now(), s.Code(), ended))
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// findSlot loads a slot or answers ErrLocationSlotNotFound.
func findSlot(ctx context.Context, slots ports.SlotRepo, code shared.LocationCode) (*slot.LocationSlot, error) {
	s, err := slots.FindByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrLocationSlotNotFound
	}
	return s, nil
}
