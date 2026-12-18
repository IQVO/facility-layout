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

// cancelingSlots cancels the pass's context once the first slot is saved,
// as a shutdown arriving in the middle of a page would, and counts loads.
type cancelingSlots struct {
	ports.SlotRepo
	cancel context.CancelFunc
	loads  *int
}

func (c cancelingSlots) FindByCode(ctx context.Context, code shared.LocationCode) (*slot.LocationSlot, error) {
	*c.loads++
	return c.SlotRepo.FindByCode(ctx, code)
}

func (c cancelingSlots) Save(ctx context.Context, s *slot.LocationSlot) error {
	err := c.SlotRepo.Save(ctx, s)
	c.cancel()
	return err
}

// TestAnnounceLegacyOutOfServiceSlotsStopsAtTheNextSlotOnceCancelled: a
// cancelled pass does not walk the rest of its page; it returns the
// context's error at the next slot, with what it did so far.
func TestAnnounceLegacyOutOfServiceSlotsStopsAtTheNextSlotOnceCancelled(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	for _, raw := range []string{legacyA, legacyB, legacyC} {
		h.storeUnderMaintenance(raw)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	loads := 0
	uc := h.announcer(0)
	uc.Slots = cancelingSlots{SlotRepo: h.slots, cancel: cancel, loads: &loads}

	res, err := uc.Execute(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res != (usecases.LegacyOutOfServiceResult{Announced: 1}) || loads != 1 || len(h.takenEvents()) != 1 {
		t.Fatalf("run = %+v after %d loads, %d events; want the first slot only", res, loads, len(h.takenEvents()))
	}
}

func TestAnnounceLegacyOutOfServiceSlotsDoesNothingWhenAlreadyCancelled(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := h.announcer(0).Execute(ctx)
	if !errors.Is(err, context.Canceled) || res != (usecases.LegacyOutOfServiceResult{}) || len(h.takenEvents()) != 0 {
		t.Fatalf("run = %+v, %v, %d events; want nothing done and context.Canceled", res, err, len(h.takenEvents()))
	}
}
