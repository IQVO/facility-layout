package main

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// TestLegacyOutOfServiceAnnouncerIsWiredOverTheCompositionRootsAdapters: the
// boot backfill (ADR 0053) reads candidates from the adapter set's legacy
// source and writes through its slot repository, publisher, clock and unit
// of work, so its period and its outbox row share one transaction.
func TestLegacyOutOfServiceAnnouncerIsWiredOverTheCompositionRootsAdapters(t *testing.T) {
	slots := memory.NewSlotRepo()
	adapters := adapterSet{
		slots: slots, legacyOutOfService: slots,
		publisher: events.NewBufferedPublisher(), unitOfWork: nopUnitOfWork{},
	}
	clock := memory.NewFixedClock(time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC))
	once := legacyOutOfServiceAnnouncer(adapters, clock, nil)

	uc, ok := once.Announcer.(*usecases.AnnounceLegacyOutOfServiceSlots)
	if !ok {
		t.Fatalf("announcer is %T, want *usecases.AnnounceLegacyOutOfServiceSlots", once.Announcer)
	}
	if uc.Slots != adapters.slots || uc.Legacy != adapters.legacyOutOfService || uc.Events != adapters.publisher ||
		uc.Clock != ports.Clock(clock) || uc.UnitOfWork != adapters.unitOfWork {
		t.Fatalf("announcer holds its own adapters, want the composition root's: %+v", uc)
	}
}

// TestLegacyOutOfServiceAnnouncerAnnouncesThenStops runs the wired backfill
// end to end over memory adapters: one legacy slot, one event, and Run
// returns by itself.
func TestLegacyOutOfServiceAnnouncerAnnouncesThenStops(t *testing.T) {
	slots := memory.NewSlotRepo()
	code, _ := shared.ParseLocationCode("WH1-STOR-AMB-A07-03-02-B")
	legacy := slot.RehydrateLocationSlot(code, "PalletRack", "Storage", slot.FunctionalAttributes{}, shared.Capacity{},
		shared.UnderMaintenance, shared.Point3D{}, shared.Dimensions{}, nil, 1)
	if err := slots.Save(context.Background(), legacy); err != nil {
		t.Fatal(err)
	}
	publisher := events.NewBufferedPublisher()
	adapters := adapterSet{slots: slots, legacyOutOfService: slots, publisher: publisher, unitOfWork: nopUnitOfWork{}}
	once := legacyOutOfServiceAnnouncer(adapters, memory.NewFixedClock(time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)), nil)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := once.Run(ctx); err != nil || ctx.Err() != nil {
		t.Fatalf("Run = %v (ctx %v), want it to return by itself", err, ctx.Err())
	}
	published := publisher.Events()
	if len(published) != 1 || published[0].EventName() != "LocationSlotTakenOutOfService" {
		t.Fatalf("published %v, want one LocationSlotTakenOutOfService", published)
	}
}
