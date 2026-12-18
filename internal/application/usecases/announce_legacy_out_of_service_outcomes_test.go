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

// raceLostSlots stands in for a replica that loses the race: just before
// this replica's Save for code, the winner records the period (on the
// shared repository) and this Save answers the version conflict.
type raceLostSlots struct {
	ports.SlotRepo
	code string
}

func (r raceLostSlots) Save(ctx context.Context, s *slot.LocationSlot) error {
	if s.Code().String() != r.code {
		return r.SlotRepo.Save(ctx, s)
	}
	winner, err := r.FindByCode(ctx, s.Code())
	if err != nil {
		return err
	}
	winner.RecordLegacyOutOfServicePeriod(fixedNow)
	if err := r.SlotRepo.Save(ctx, winner); err != nil {
		return err
	}
	return ports.ErrConcurrentModification
}

// TestAnnounceLegacyOutOfServiceSlotsCountsALostRaceAsNoLongerQualifying: a
// version conflict whose reloaded slot no longer qualifies (another replica
// announced it, or it was returned) is not work left behind: it is counted
// with the slots that no longer qualify, so a multi-replica first boot ends
// with a clean pass.
func TestAnnounceLegacyOutOfServiceSlotsCountsALostRaceAsNoLongerQualifying(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	h.storeUnderMaintenance(legacyB)
	uc := h.announcer(0)
	uc.Slots = raceLostSlots{SlotRepo: h.slots, code: legacyA}

	res, err := uc.Execute(h.ctx())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{Announced: 1, NoLongerQualifies: 1}) {
		t.Fatalf("run = %+v, %v; want 1 announced, 1 no longer qualifying, no conflict", res, err)
	}
	if res.LeftBehind(nil) {
		t.Fatal("a lost race must not leave work behind")
	}
	if taken := h.takenEvents(); len(taken) != 1 || taken[0].LocationCode != legacyB {
		t.Fatalf("taken = %+v, want only %s (the winner announced %s)", taken, legacyB, legacyA)
	}
}

// failingReloadSlots answers the version conflict on Save, then fails the
// reload that checks whether the slot still qualifies.
type failingReloadSlots struct {
	ports.SlotRepo
	loads *int
	err   error
}

func (f failingReloadSlots) FindByCode(ctx context.Context, code shared.LocationCode) (*slot.LocationSlot, error) {
	*f.loads++
	if *f.loads > 1 {
		return nil, f.err
	}
	return f.SlotRepo.FindByCode(ctx, code)
}

func (failingReloadSlots) Save(context.Context, *slot.LocationSlot) error {
	return ports.ErrConcurrentModification
}

func TestAnnounceLegacyOutOfServiceSlotsReportsAFailedReloadAfterAConflict(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	boom := errors.New("connection reset")
	loads := 0
	uc := h.announcer(0)
	uc.Slots = failingReloadSlots{SlotRepo: h.slots, loads: &loads, err: boom}

	res, err := uc.Execute(h.ctx())
	assertErrorIs(t, err, boom)
	if res != (usecases.LegacyOutOfServiceResult{}) || !res.LeftBehind(err) {
		t.Fatalf("run = %+v, %v; want nothing counted and the error left behind", res, err)
	}
}

func TestLegacyOutOfServiceResultLeftBehind(t *testing.T) {
	cases := map[string]struct {
		res  usecases.LegacyOutOfServiceResult
		err  error
		want bool
	}{
		"clean":               {res: usecases.LegacyOutOfServiceResult{Announced: 3, NoLongerQualifies: 2}},
		"a conflict":          {res: usecases.LegacyOutOfServiceResult{Conflicted: 1}, want: true},
		"an error":            {err: errors.New("boom"), want: true},
		"nothing to announce": {},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := tc.res.LeftBehind(tc.err); got != tc.want {
				t.Fatalf("LeftBehind(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
