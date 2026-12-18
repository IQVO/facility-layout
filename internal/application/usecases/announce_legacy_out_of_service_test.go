package usecases_test

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

const (
	legacyA = "WH1-STOR-AMB-A07-01-01-A"
	legacyB = "WH1-STOR-AMB-A07-02-01-A"
	legacyC = "WH1-STOR-AMB-A07-03-01-A"
)

func (h *harness) announcer(batch int) *usecases.AnnounceLegacyOutOfServiceSlots {
	return &usecases.AnnounceLegacyOutOfServiceSlots{
		Slots: h.slots, Legacy: h.slots, Events: h.publisher, Clock: h.clock, Batch: batch,
	}
}

// storeUnderMaintenance registers raw and rewrites it as a row stored
// UnderMaintenance before periods were recorded (no period).
func (h *harness) storeUnderMaintenance(raw string) {
	h.t.Helper()
	h.mustRegisterSlot(raw, "PalletRack")
	s, err := h.slots.FindByCode(h.ctx(), mustCode(h.t, raw))
	if err != nil {
		h.t.Fatal(err)
	}
	legacy := slot.RehydrateLocationSlot(s.Code(), s.LocationType(), s.Role(), s.Functional(), s.Capacity(),
		shared.UnderMaintenance, s.Position(), s.Dimensions(), s.PickSequence(), s.Version())
	if err := h.slots.Save(h.ctx(), legacy); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) takenEvents() []shared.LocationSlotTakenOutOfService {
	var out []shared.LocationSlotTakenOutOfService
	for _, e := range h.publisher.Events() {
		if taken, ok := e.(shared.LocationSlotTakenOutOfService); ok {
			out = append(out, taken)
		}
	}
	return out
}

// TestAnnounceLegacyOutOfServiceSlotsRecordsAndPublishesOnce: every slot
// stored UnderMaintenance with no period gets reason OTHER since now, no
// expected return, and one LocationSlotTakenOutOfService carrying exactly
// that period; a second run records and publishes nothing.
func TestAnnounceLegacyOutOfServiceSlotsRecordsAndPublishesOnce(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	h.storeUnderMaintenance(legacyB)
	h.mustRegisterSlot(legacyC, "PalletRack")

	res, err := h.announcer(0).Execute(h.ctx())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{Announced: 2}) {
		t.Fatalf("first run = %+v, %v; want 2 announced", res, err)
	}
	h.assertAnnouncedOnce(legacyA, legacyB)
	h.assertStatus(legacyC, shared.Active)

	before := len(h.publisher.Events())
	res, err = h.announcer(0).Execute(h.ctx())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{}) || len(h.publisher.Events()) != before {
		t.Fatalf("second run = %+v, %v, %d new events; want nothing", res, err, len(h.publisher.Events())-before)
	}
}

// TestAnnounceLegacyOutOfServiceSlotsPagesPastTheBatch: a batch smaller
// than the backlog still reaches every slot, each exactly once.
func TestAnnounceLegacyOutOfServiceSlotsPagesPastTheBatch(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	for _, raw := range []string{legacyA, legacyB, legacyC} {
		h.storeUnderMaintenance(raw)
	}
	res, err := h.announcer(1).Execute(h.ctx())
	if err != nil || res.Announced != 3 || len(h.takenEvents()) != 3 {
		t.Fatalf("run = %+v, %v, %d events; want 3 announced", res, err, len(h.takenEvents()))
	}
}

// conflictingSlots answers ErrConcurrentModification (or err) on Save for
// one code, as the Postgres version guard does when another writer changed
// the slot between the read and the write.
type conflictingSlots struct {
	ports.SlotRepo
	code string
	err  error
}

func (c conflictingSlots) Save(ctx context.Context, s *slot.LocationSlot) error {
	if s.Code().String() == c.code {
		return c.err
	}
	return c.SlotRepo.Save(ctx, s)
}

// FindByCode hands out a detached copy, as Postgres does: the memory twin
// returns its stored pointer, so a period recorded on a slot whose save was
// refused would otherwise show up on the reload.
func (c conflictingSlots) FindByCode(ctx context.Context, code shared.LocationCode) (*slot.LocationSlot, error) {
	s, err := c.SlotRepo.FindByCode(ctx, code)
	if err != nil || s == nil {
		return s, err
	}
	copied := slot.RehydrateLocationSlot(s.Code(), s.LocationType(), s.Role(), s.Functional(), s.Capacity(),
		s.Status(), s.Position(), s.Dimensions(), s.PickSequence(), s.Version())
	if period, out := s.OutOfService(); out && !period.Since.IsZero() {
		copied.WithPersistedOutOfService(&period)
	}
	return copied, nil
}

// recordingUnitOfWork marks whether the work it bracketed failed, standing
// in for the transaction a failure rolls back.
type recordingUnitOfWork struct{ rolledBack int }

func (u *recordingUnitOfWork) Execute(ctx context.Context, fn func(context.Context) error) error {
	err := fn(ctx)
	if err != nil {
		u.rolledBack++
	}
	return err
}

func TestAnnounceLegacyOutOfServiceSlotsSkipsASlotChangedConcurrently(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	h.storeUnderMaintenance(legacyB)
	uow := &recordingUnitOfWork{}
	uc := h.announcer(0)
	uc.Slots = conflictingSlots{SlotRepo: h.slots, code: legacyA, err: ports.ErrConcurrentModification}
	uc.UnitOfWork = uow

	res, err := uc.Execute(h.ctx())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{Announced: 1, Conflicted: 1}) {
		t.Fatalf("run = %+v, %v; want 1 announced, 1 conflicted", res, err)
	}
	if taken := h.takenEvents(); len(taken) != 1 || taken[0].LocationCode != legacyB || uow.rolledBack != 1 {
		t.Fatalf("taken = %+v, rolled back %d; want only %s and one rollback", taken, uow.rolledBack, legacyB)
	}
}

func TestAnnounceLegacyOutOfServiceSlotsReportsFailuresAndGoesOn(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	h.storeUnderMaintenance(legacyB)
	boom := errors.New("disk full")
	uc := h.announcer(0)
	uc.Slots = conflictingSlots{SlotRepo: h.slots, code: legacyA, err: boom}

	res, err := uc.Execute(h.ctx())
	assertErrorIs(t, err, boom)
	if err.Error() != "announce legacy out-of-service slot "+legacyA+": disk full" {
		t.Fatalf("error = %q", err)
	}
	if res != (usecases.LegacyOutOfServiceResult{Announced: 1}) {
		t.Fatalf("run = %+v, want the other slot announced", res)
	}
}

// failingLegacySource refuses to list.
type failingLegacySource struct{ err error }

func (f failingLegacySource) ListLegacyOutOfService(context.Context, string, int) ([]shared.LocationCode, error) {
	return nil, f.err
}

func TestAnnounceLegacyOutOfServiceSlotsReportsAListFailure(t *testing.T) {
	h := newHarness(t)
	boom := errors.New("connection reset")
	uc := h.announcer(0)
	uc.Legacy = failingLegacySource{err: boom}
	_, err := uc.Execute(h.ctx())
	assertErrorIs(t, err, boom)
	if err.Error() != "list legacy out-of-service slots: connection reset" {
		t.Fatalf("error = %q", err)
	}
}

// vanishingLegacySource lists a code the slot repository no longer holds,
// and a slot that is no longer a legacy one when loaded.
type vanishingLegacySource struct{ codes []shared.LocationCode }

func (v vanishingLegacySource) ListLegacyOutOfService(_ context.Context, after string, _ int) ([]shared.LocationCode, error) {
	if after != "" {
		return nil, nil
	}
	return v.codes, nil
}

func TestAnnounceLegacyOutOfServiceSlotsSkipsASlotThatNoLongerQualifies(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.mustRegisterSlot(legacyC, "PalletRack")
	uc := h.announcer(0)
	uc.Legacy = vanishingLegacySource{codes: []shared.LocationCode{mustCode(t, legacyA), mustCode(t, legacyC)}}
	res, err := uc.Execute(h.ctx())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{NoLongerQualifies: 2}) || len(h.takenEvents()) != 0 {
		t.Fatalf("run = %+v, %v, %d events; want 2 no longer qualifying and nothing published", res, err, len(h.takenEvents()))
	}
}

// assertAnnouncedOnce checks one LocationSlotTakenOutOfService per code, in
// order, each with reason OTHER since now and no expected return, and the
// same period recorded on the stored slot.
func (h *harness) assertAnnouncedOnce(codes ...string) {
	h.t.Helper()
	taken := h.takenEvents()
	if len(taken) != len(codes) {
		h.t.Fatalf("taken events = %+v, want one per %v", taken, codes)
	}
	for i, e := range taken {
		if e.LocationCode != codes[i] {
			h.t.Fatalf("taken events = %+v, want %v in order", taken, codes)
		}
		if e.Reason != shared.OutOfServiceOther || !e.Since.Equal(fixedNow) || e.ExpectedBackAt != nil || !e.OccurredAt().Equal(fixedNow) {
			h.t.Fatalf("event %+v, want reason OTHER since %v with no expected return", e, fixedNow)
		}
		h.assertStoredPeriod(e.LocationCode)
	}
}

func (h *harness) assertStoredPeriod(raw string) {
	h.t.Helper()
	stored, _ := h.slots.FindByCode(h.ctx(), mustCode(h.t, raw))
	period, out := stored.OutOfService()
	if !out || stored.Status() != shared.UnderMaintenance || period.Reason != shared.OutOfServiceOther || !period.Since.Equal(fixedNow) {
		h.t.Fatalf("%s stored as %s %+v, want the recorded period", raw, stored.Status(), period)
	}
}

func (h *harness) assertStatus(raw string, want shared.Status) {
	h.t.Helper()
	if stored, _ := h.slots.FindByCode(h.ctx(), mustCode(h.t, raw)); stored.Status() != want {
		h.t.Fatalf("%s status = %s, want %s", raw, stored.Status(), want)
	}
}
