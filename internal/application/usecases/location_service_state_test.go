package usecases_test

import (
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

const oosCode = "WH1-STOR-AMB-A07-03-02-B"

func TestTakeLocationOutOfServiceAndReturn(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.mustRegisterSlot(oosCode, "PalletRack")
	back := fixedNow.Add(24 * time.Hour)

	s, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "DAMAGE", &back)
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	rec, out := s.OutOfService()
	if !out || rec.Reason != shared.OutOfServiceDamage || !rec.Since.Equal(fixedNow) || !rec.ExpectedBackAt.Equal(back) {
		t.Fatalf("record = %+v, out = %v", rec, out)
	}
	h.assertPublished("LocationSlotTakenOutOfService")
	stored, _ := h.slots.FindByCode(h.ctx(), mustCode(t, oosCode))
	if stored.Status() != shared.UnderMaintenance {
		t.Fatalf("not persisted as UnderMaintenance: status %s", stored.Status())
	}

	s, err = h.returnToService.Execute(h.ctx(), mustCode(t, oosCode))
	if err != nil {
		t.Fatalf("return: %v", err)
	}
	if s.Status() != shared.Active {
		t.Fatal("slot must be back in service")
	}
	h.assertPublished("LocationSlotReturnedToService")
	stored, _ = h.slots.FindByCode(h.ctx(), mustCode(t, oosCode))
	if stored.Status() != shared.Active {
		t.Fatal("return not persisted")
	}
}

func TestDecommissionOfAnOutOfServiceLocation(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.mustRegisterSlot(oosCode, "PalletRack")
	if _, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "REPAIR", nil); err != nil {
		t.Fatal(err)
	}
	if err := h.decommissionSlot.Execute(h.ctx(), mustCode(t, oosCode)); err != nil {
		t.Fatalf("decommission: %v", err)
	}
	h.assertPublished("LocationSlotDecommissioned")
	h.assertNotPublished("LocationSlotReturnedToService")
	stored, _ := h.slots.FindByCode(h.ctx(), mustCode(t, oosCode))
	if _, out := stored.OutOfService(); out || stored.Status() != shared.Decommissioned {
		t.Fatal("the retirement must clear the out-of-service record")
	}
	_, err := h.returnToService.Execute(h.ctx(), mustCode(t, oosCode))
	assertErrorIs(t, err, slot.ErrSlotDecommissioned)
}

func TestTakeLocationOutOfServiceRefusals(t *testing.T) {
	t.Run("unknown reason, before touching the slot", func(t *testing.T) {
		h := newHarness(t)
		h.seedAmbientAisle()
		h.mustRegisterSlot(oosCode, "PalletRack")
		_, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "BROKEN", nil)
		assertErrorIs(t, err, shared.ErrUnknownOutOfServiceReason)
		h.assertNotPublished("LocationSlotTakenOutOfService")
	})
	t.Run("unknown slot", func(t *testing.T) {
		h := newHarness(t)
		_, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "REPAIR", nil)
		assertErrorIs(t, err, usecases.ErrLocationSlotNotFound)
		_, err = h.returnToService.Execute(h.ctx(), mustCode(t, oosCode))
		assertErrorIs(t, err, usecases.ErrLocationSlotNotFound)
	})
	t.Run("expected back not after now", func(t *testing.T) {
		h := newHarness(t)
		h.seedAmbientAisle()
		h.mustRegisterSlot(oosCode, "PalletRack")
		at := fixedNow
		_, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "REPAIR", &at)
		assertErrorIs(t, err, shared.ErrExpectedBackNotAfterNow)
		h.assertNotPublished("LocationSlotTakenOutOfService")
	})
	t.Run("twice", func(t *testing.T) {
		h := newHarness(t)
		h.seedAmbientAisle()
		h.mustRegisterSlot(oosCode, "PalletRack")
		if _, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "REPAIR", nil); err != nil {
			t.Fatal(err)
		}
		_, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "CLEANING", nil)
		assertErrorIs(t, err, slot.ErrAlreadyOutOfService)
	})
	t.Run("return of an in-service slot", func(t *testing.T) {
		h := newHarness(t)
		h.seedAmbientAisle()
		h.mustRegisterSlot(oosCode, "PalletRack")
		_, err := h.returnToService.Execute(h.ctx(), mustCode(t, oosCode))
		assertErrorIs(t, err, slot.ErrNotOutOfService)
		h.assertNotPublished("LocationSlotReturnedToService")
	})
	t.Run("decommissioned slot", func(t *testing.T) {
		h := newHarness(t)
		h.seedAmbientAisle()
		h.mustRegisterSlot(oosCode, "PalletRack")
		if err := h.decommissionSlot.Execute(h.ctx(), mustCode(t, oosCode)); err != nil {
			t.Fatal(err)
		}
		_, err := h.takeOutOfService.Execute(h.ctx(), mustCode(t, oosCode), "REPAIR", nil)
		assertErrorIs(t, err, slot.ErrSlotDecommissioned)
	})
}
