package usecases

import (
	"context"
	"sort"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
	"github.com/claudioed/facility-layout/internal/domain/structure"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// The single-resource reads below exist so that every 201 this service
// returns can carry a Location header that actually resolves: a Location
// pointing at a URL with no GET is not REST maturity level 2.

// GetZone reads one Zone by its id.
type GetZone struct {
	Zones ports.ZoneRepo
}

// Execute returns the zone, or ErrZoneNotFound.
func (uc *GetZone) Execute(ctx context.Context, id string) (*zone.Zone, error) {
	z, err := uc.Zones.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if z == nil {
		return nil, ErrZoneNotFound
	}
	return z, nil
}

// GetAisle reads one Aisle by its id.
type GetAisle struct {
	Aisles ports.AisleRepo
}

// Execute returns the aisle, or ErrAisleNotFound.
func (uc *GetAisle) Execute(ctx context.Context, id string) (*aisle.Aisle, error) {
	a, err := uc.Aisles.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, ErrAisleNotFound
	}
	return a, nil
}

// GetLocationType reads one LocationType by its name.
type GetLocationType struct {
	LocationTypes ports.LocationTypeRepo
}

// Execute returns the location type, or ErrLocationTypeNotFound.
func (uc *GetLocationType) Execute(ctx context.Context, name string) (placement.LocationType, error) {
	t, err := uc.LocationTypes.FindByName(ctx, name)
	if err != nil {
		return placement.LocationType{}, err
	}
	if t == nil {
		return placement.LocationType{}, ErrLocationTypeNotFound
	}
	return *t, nil
}

// GetPlacementRule reads one PlacementRule by its id.
type GetPlacementRule struct {
	Rules ports.PlacementRuleRepo
}

// Execute returns the rule, or ErrPlacementRuleNotFound.
func (uc *GetPlacementRule) Execute(ctx context.Context, id string) (placement.PlacementRule, error) {
	rule, err := uc.Rules.FindByID(ctx, id)
	if err != nil {
		return placement.PlacementRule{}, err
	}
	if rule == nil {
		return placement.PlacementRule{}, ErrPlacementRuleNotFound
	}
	return *rule, nil
}

// LocationClassification is the answer of GetLocationClassification: the
// parent Zone, and the access class that applies to the location (ADR-0054).
type LocationClassification struct {
	Zone *zone.Zone
	// AccessClass is the class resolved for the slot's level, "" when the
	// aisle declares none for it. FLOOR is reported when declared (it is a
	// real answer); deriving no capability from it is the consumer's rule.
	AccessClass shared.AccessClass
}

// GetLocationClassification resolves a LocationSlot's LocationCode to its
// parent Zone and returns that Zone's Hazmat/TemperatureClass attributes,
// plus the access class its Aisle declares for the slot's level (ADR-0054:
// levelAccess[level] ?? accessClass) — the cheap, denormalized read a
// cross-context caller (e.g. inventory-storage validating a classified
// SKU's stow target) needs without duplicating Zone or Aisle data of its
// own. This context remains the source of truth for those attributes; this
// use case only joins a slot to its zone and aisle, the same FindByCode ->
// FindByID(ZoneID) resolution RegisterLocationSlot's chain-of-custody check
// performs, composed from the same ports rather than a new query path.
type GetLocationClassification struct {
	Slots  ports.SlotRepo
	Zones  ports.ZoneRepo
	Aisles ports.AisleRepo
}

// Execute returns the slot's classification, or ErrLocationSlotNotFound if
// the slot itself does not exist, or ErrZoneNotFound if (in a state that
// should be unreachable given the chain-of-custody invariant enforced at
// registration time) its zone cannot be resolved. An aisle that cannot be
// resolved, or that declares nothing for the level, leaves the access class
// empty: the read never fails because a profile is absent.
func (uc *GetLocationClassification) Execute(ctx context.Context, code shared.LocationCode) (*LocationClassification, error) {
	s, err := uc.Slots.FindByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrLocationSlotNotFound
	}

	z, err := uc.Zones.FindByID(ctx, code.ZoneID())
	if err != nil {
		return nil, err
	}
	if z == nil {
		return nil, ErrZoneNotFound
	}

	a, err := uc.Aisles.FindByID(ctx, code.AisleID())
	if err != nil {
		return nil, err
	}
	out := &LocationClassification{Zone: z}
	if a != nil {
		if class, ok := a.AccessProfile().Resolve(code.Level()); ok {
			out.AccessClass = class
		}
	}
	return out, nil
}

// ListLocationsByRole reads every LocationSlot at a site whose LocationRole
// matches (ADR-0016). It answers "where are this site's dock doors" without
// walking the full nested site layout.
type ListLocationsByRole struct {
	Sites ports.SiteRepo
	Zones ports.ZoneRepo
	Slots ports.SlotRepo
}

// Execute returns every slot at siteCode whose Role() equals role, ordered
// zone -> aisle -> bay -> level -> position, or ErrSiteNotFound.
func (uc *ListLocationsByRole) Execute(ctx context.Context, siteCode string, role placement.LocationRole) ([]*slot.LocationSlot, error) {
	s, err := uc.Sites.FindByCode(ctx, siteCode)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrSiteNotFound
	}

	zones, err := uc.Zones.ListBySite(ctx, siteCode)
	if err != nil {
		return nil, err
	}
	sort.Slice(zones, func(i, j int) bool { return zones[i].ID() < zones[j].ID() })

	out := make([]*slot.LocationSlot, 0)
	for _, z := range zones {
		slots, err := uc.Slots.ListByZone(ctx, z.ID())
		if err != nil {
			return nil, err
		}
		for _, sl := range slots {
			if sl.Role() == role {
				out = append(out, sl)
			}
		}
	}
	sortSlotsByCoordinate(out)
	return out, nil
}

// ListFixedStructures reads every FixedStructure at a site (ADR-0017): the
// walls, columns, offices, and conveyors drawn on its floor plan.
type ListFixedStructures struct {
	Sites      ports.SiteRepo
	Structures ports.FixedStructureRepo
}

// Execute returns every structure at siteCode, ordered by id, or
// ErrSiteNotFound.
func (uc *ListFixedStructures) Execute(ctx context.Context, siteCode string) ([]*structure.FixedStructure, error) {
	s, err := uc.Sites.FindByCode(ctx, siteCode)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrSiteNotFound
	}
	return uc.Structures.ListBySite(ctx, siteCode)
}
