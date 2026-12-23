package usecases

import (
	"context"
	"errors"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// DeclareAisleAccessProfile records how the levels of an aisle are reached
// (ADR-0054): a default class and a class per level. It is an update to an
// existing aisle, not a registration: the aisle must exist and must not be
// Decommissioned. The profile is the whole answer, so a declaration replaces
// the previous one and an empty profile clears it.
type DeclareAisleAccessProfile struct {
	// Zones supplies the site code the event announces.
	Zones  ports.ZoneRepo
	Aisles ports.AisleRepo
	Events ports.EventPublisher
	Clock  ports.Clock
	// UnitOfWork brackets the profile write + Publish atomically (ADR-0018,
	// optional).
	UnitOfWork ports.UnitOfWork
}

// Execute validates the profile, records it on the aisle and publishes
// AisleAccessProfileDeclared. A missing aisle is ErrAisleNotFound; a retired
// aisle aisle.ErrAisleDecommissioned; a class outside the vocabulary
// shared.ErrUnknownAccessClass; a bad level key or more than
// aisle.MaxLevelAccessEntries levels aisle.ErrInvalidLevelAccess. Declaring
// the profile the aisle already has writes nothing and publishes nothing: it
// returns the aisle as it is.
//
// The write goes through AisleRepo.SaveAccessProfile, never Save, so a
// declaration cannot revert a concurrent geometry update nor be reverted by
// one (ADR-0054).
func (uc *DeclareAisleAccessProfile) Execute(ctx context.Context, aisleID string, profile aisle.AccessProfile) (*aisle.Aisle, error) {
	a, err := uc.Aisles.FindByID(ctx, aisleID)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, ErrAisleNotFound
	}
	changed, err := a.DeclareAccessProfile(profile)
	if err != nil {
		return nil, err
	}
	// The aisle already has this profile: a PUT of the current value is
	// idempotent, so nothing is written and nothing is announced.
	if !changed {
		return a, nil
	}
	parent, err := uc.Zones.FindByID(ctx, a.ZoneID())
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, ErrZoneNotFound
	}
	declared := a.AccessProfile()
	err = atomically(ctx, uc.UnitOfWork, func(ctx context.Context) error {
		if err := uc.Aisles.SaveAccessProfile(ctx, a); err != nil {
			// The aisle was there a moment ago (FindByID) and is gone now.
			if errors.Is(err, ports.ErrNotFound) {
				return ErrAisleNotFound
			}
			return err
		}
		return uc.Events.Publish(ctx, shared.NewAisleAccessProfileDeclared(
			uc.Clock.Now(), a.ID(), a.ZoneID(), parent.SiteCode(), declared.Default, declared.Levels))
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}
