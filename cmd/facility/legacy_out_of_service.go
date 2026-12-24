package main

import (
	"log/slog"

	"github.com/claudioed/facility-layout/internal/adapters/inbound/backfill"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
)

// legacyOutOfServiceAnnouncer builds the ADR 0053 one-shot backfill over the
// wired adapters: it records the missing period of every slot stored
// UnderMaintenance before periods existed and publishes
// LocationSlotTakenOutOfService through the outbox, then stops. It has no
// switch: once every such slot is announced, a pass finds nothing.
func legacyOutOfServiceAnnouncer(a adapterSet, clock ports.Clock, logger *slog.Logger) *backfill.Once {
	return &backfill.Once{
		Announcer: &usecases.AnnounceLegacyOutOfServiceSlots{
			Slots: a.slots, Legacy: a.legacyOutOfService, Events: a.publisher, Clock: clock,
			UnitOfWork: a.unitOfWork,
		},
		Logger: logger,
	}
}
