package usecases

import (
	"context"
	"errors"
	"fmt"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// legacyOutOfServiceBatch is the default page of candidates one list call
// returns; the pass keeps paging by code until a page comes back short.
const legacyOutOfServiceBatch = 500

// AnnounceLegacyOutOfServiceSlots is the one-shot backfill of ADR-0053. A
// slot stored UnderMaintenance before out-of-service periods existed
// (ADR-0052) has no period and never published
// LocationSlotTakenOutOfService, so a consumer that learns service state
// from the events treats it as in service until its return. For every such
// slot this records the period it was missing (reason OTHER, since the
// announcement, no expected return) and publishes
// LocationSlotTakenOutOfService through the transactional outbox, in the
// same unit of work as the slot row.
//
// It is safe to run again and on every replica at once: a slot with a
// recorded period is no longer a candidate, so a second run publishes
// nothing, and the slot's version guard (ADR-0025) turns a race with
// another replica or a concurrent command into
// ports.ErrConcurrentModification for the loser, whose outbox row rolls
// back with it.
type AnnounceLegacyOutOfServiceSlots struct {
	Slots  ports.SlotRepo
	Legacy ports.LegacyOutOfServiceSource
	Events ports.EventPublisher
	Clock  ports.Clock
	// UnitOfWork brackets Save + Publish atomically (ADR-0018, optional).
	UnitOfWork ports.UnitOfWork
	// Batch bounds one page of candidates; zero or less means 500.
	Batch int
}

// Execute runs one pass over every candidate. A failure on one slot does
// not stop the others; all failures are returned joined after the pass. A
// cancelled ctx stops the pass at the next slot, with the context's error.
func (uc *AnnounceLegacyOutOfServiceSlots) Execute(ctx context.Context) (LegacyOutOfServiceResult, error) {
	var res LegacyOutOfServiceResult
	var errs []error
	batch := uc.Batch
	if batch <= 0 {
		batch = legacyOutOfServiceBatch
	}
	after := ""
	for {
		codes, err := uc.Legacy.ListLegacyOutOfService(ctx, after, batch)
		if err != nil {
			errs = append(errs, fmt.Errorf("list legacy out-of-service slots: %w", err))
			return res, errors.Join(errs...)
		}
		for _, raw := range codes {
			if err := ctx.Err(); err != nil {
				return res, errors.Join(append(errs, err)...)
			}
			if err := uc.visit(ctx, raw, &res); err != nil {
				errs = append(errs, err)
			}
		}
		if len(codes) < batch {
			return res, errors.Join(errs...)
		}
		after = codes[len(codes)-1]
	}
}

// visit handles one stored code: an unreadable one is counted and skipped
// (the cursor still moves past it), a readable one is announced.
func (uc *AnnounceLegacyOutOfServiceSlots) visit(ctx context.Context, raw string, res *LegacyOutOfServiceResult) error {
	code, err := shared.ParseLocationCode(raw)
	if err != nil {
		res.unreadable(raw)
		return nil
	}
	outcome, err := uc.announce(ctx, code)
	res.count(outcome)
	if err != nil {
		return fmt.Errorf("announce legacy out-of-service slot %s: %w", code, err)
	}
	return nil
}

// announce records one slot's period and publishes the fact in one unit of
// work, and says what the candidate came to.
func (uc *AnnounceLegacyOutOfServiceSlots) announce(ctx context.Context, code shared.LocationCode) (legacyOutcome, error) {
	s, err := uc.Slots.FindByCode(ctx, code)
	if err != nil {
		return legacyFailed, err
	}
	if s == nil {
		return legacyNoLongerQualifies, nil
	}
	now := uc.Clock.Now()
	if !s.RecordLegacyOutOfServicePeriod(now) {
		return legacyNoLongerQualifies, nil
	}
	period, _ := s.OutOfService()
	err = atomically(ctx, uc.UnitOfWork, func(ctx context.Context) error {
		if err := uc.Slots.Save(ctx, s); err != nil {
			return err
		}
		return uc.Events.Publish(ctx, shared.NewLocationSlotTakenOutOfService(now, s.Code(), period))
	})
	if errors.Is(err, ports.ErrConcurrentModification) {
		return uc.afterConflict(ctx, code)
	}
	if err != nil {
		return legacyFailed, err
	}
	return legacyAnnounced, nil
}
