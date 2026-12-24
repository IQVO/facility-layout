package usecases

import (
	"context"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// DeclareZoneTrafficMode records who may work in a zone — PEDESTRIAN,
// ROBOT_ONLY or SHARED — on an existing zone (ADR-0049). It is an update to
// an existing zone, not a registration: the zone must exist and must not be
// Decommissioned.
type DeclareZoneTrafficMode struct {
	Zones  ports.ZoneRepo
	Events ports.EventPublisher
	Clock  ports.Clock
	// UnitOfWork brackets Save + Publish atomically (ADR-0018, optional).
	UnitOfWork ports.UnitOfWork
}

// Execute validates trafficMode, records it on the zone and publishes
// ZoneTrafficModeDeclared. An unknown value is shared.ErrUnknownTrafficMode;
// a missing zone ErrZoneNotFound; a retired zone zone.ErrZoneDecommissioned.
// Declaring the mode the zone already has writes nothing and publishes
// nothing: it returns the zone as it is.
func (uc *DeclareZoneTrafficMode) Execute(ctx context.Context, zoneID, trafficMode string) (*zone.Zone, error) {
	mode, err := shared.ParseTrafficMode(trafficMode)
	if err != nil {
		return nil, err
	}
	z, err := uc.Zones.FindByID(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	if z == nil {
		return nil, ErrZoneNotFound
	}
	previous, err := z.DeclareTrafficMode(mode)
	if err != nil {
		return nil, err
	}
	// The zone already has this mode: a PUT of the current value is
	// idempotent, so nothing is written and nothing is announced.
	if previous == mode {
		return z, nil
	}
	err = atomically(ctx, uc.UnitOfWork, func(ctx context.Context) error {
		if err := uc.Zones.Save(ctx, z); err != nil {
			return err
		}
		return uc.Events.Publish(ctx, shared.NewZoneTrafficModeDeclared(uc.Clock.Now(), z.ID(), z.SiteCode(), mode, previous))
	})
	if err != nil {
		return nil, err
	}
	return z, nil
}
