package cloudevents

import (
	"fmt"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// This file owns the JSON wire shape of every facility-layout domain event.
// The domain events (internal/domain/shared/events.go) carry no serialisation
// tags: what goes into the CloudEvent `data` (and the log publisher's
// `payload`) is defined here, as adapter DTOs plus explicit mapping from each
// domain event. The field names are the Published Language that downstream
// Conformists (inventory-storage, wes-work-planning, ...) decode; they are
// pinned byte-for-byte by the golden files under
// internal/adapters/outbound/kafka/testdata/wire, so a rename here fails CI
// instead of silently breaking a consumer. Field order is the wire order.

// wireEnvelope is the common prefix of every event payload.
type wireEnvelope struct {
	EventName  string    `json:"eventName"`
	EventType  string    `json:"eventType"`
	OccurredAt time.Time `json:"occurredAt"`
}

func envelopeOf(e shared.DomainEvent) wireEnvelope {
	return wireEnvelope{EventName: e.EventName(), EventType: e.EventType(), OccurredAt: e.OccurredAt()}
}

type siteRegisteredData struct {
	wireEnvelope
	SiteCode string `json:"siteCode"`
	SiteName string `json:"siteName"`
	SiteRole string `json:"siteRole"`
	GLN      string `json:"gln,omitempty"`
}

type siteRoleChangedData struct {
	wireEnvelope
	SiteCode         string `json:"siteCode"`
	SiteRole         string `json:"siteRole"`
	PreviousSiteRole string `json:"previousSiteRole"`
}

type siteCapabilityChangedData struct {
	wireEnvelope
	SiteCode                   string `json:"site_code"`
	TransferOriginEnabled      bool   `json:"transfer_origin_enabled"`
	TransferDestinationEnabled bool   `json:"transfer_destination_enabled"`
	CapabilityRevision         int64  `json:"capability_revision"`
}

type zoneRegisteredData struct {
	wireEnvelope
	ZoneID           string `json:"zoneId"`
	SiteCode         string `json:"siteCode"`
	AreaCode         string `json:"areaCode"`
	ZoneCode         string `json:"zoneCode"`
	TemperatureClass string `json:"temperatureClass"`
	Hazmat           bool   `json:"hazmat"`
	GLN              string `json:"gln,omitempty"`
}

type aisleRegisteredData struct {
	wireEnvelope
	AisleID      string `json:"aisleId"`
	ZoneID       string `json:"zoneId"`
	AisleCode    string `json:"aisleCode"`
	SequenceHint int    `json:"sequenceHint"`
	Direction    string `json:"direction"`
}

type locationTypeRegisteredData struct {
	wireEnvelope
	LocationType string  `json:"locationType"`
	Role         string  `json:"role"`
	MaxWeightKg  float64 `json:"maxWeightKg,omitempty"`
	MaxVolumeM3  float64 `json:"maxVolumeM3,omitempty"`
}

type placementRuleDefinedData struct {
	wireEnvelope
	RuleID       string `json:"ruleId"`
	LocationType string `json:"locationType"`
	Effect       string `json:"effect"`
	Predicate    string `json:"predicate"`
}

type locationSlotRegisteredData struct {
	wireEnvelope
	LocationCode string   `json:"locationCode"`
	AisleID      string   `json:"aisleId"`
	ZoneID       string   `json:"zoneId"`
	LocationType string   `json:"locationType"`
	Role         string   `json:"role"`
	DockFlow     string   `json:"dockFlow,omitempty"`
	Activities   []string `json:"activities,omitempty"`
	MaxWeightKg  float64  `json:"maxWeightKg,omitempty"`
	MaxVolumeM3  float64  `json:"maxVolumeM3,omitempty"`
	HandlingUnit string   `json:"handlingUnit,omitempty"`
	GLN          string   `json:"gln,omitempty"`
	SpotKind     string   `json:"spotKind,omitempty"`
}

type locationSlotHandlingUnitDeclaredData struct {
	wireEnvelope
	LocationCode string    `json:"locationCode"`
	HandlingUnit string    `json:"handlingUnit"`
	DeclaredAt   time.Time `json:"declaredAt"`
}

type locationSlotDecommissionedData struct {
	wireEnvelope
	LocationCode string `json:"locationCode"`
}

// zoneTrafficModeDeclaredData is the wire shape of ADR-0049's traffic-mode
// event. Both modes are always present: the zone is never without one, so
// there is no omitempty here.
type zoneTrafficModeDeclaredData struct {
	wireEnvelope
	ZoneID              string    `json:"zoneId"`
	SiteCode            string    `json:"siteCode"`
	TrafficMode         string    `json:"trafficMode"`
	PreviousTrafficMode string    `json:"previousTrafficMode"`
	DeclaredAt          time.Time `json:"declaredAt"`
}

type facilityLayoutImportedData struct {
	wireEnvelope
	RowsSubmitted int `json:"rowsSubmitted"`
	SlotsImported int `json:"slotsImported"`
	RowsRejected  int `json:"rowsRejected"`
}

type locationGeometryUpdatedData struct {
	wireEnvelope
	LocationCode string  `json:"locationCode"`
	XM           float64 `json:"xM"`
	YM           float64 `json:"yM"`
	ZM           float64 `json:"zM"`
	WidthM       float64 `json:"widthM"`
	DepthM       float64 `json:"depthM"`
	HeightM      float64 `json:"heightM"`
	PickSequence *int    `json:"pickSequence,omitempty"`
}

type aisleGeometryUpdatedData struct {
	wireEnvelope
	AisleID string  `json:"aisleId"`
	StartXM float64 `json:"startXM"`
	StartYM float64 `json:"startYM"`
	StartZM float64 `json:"startZM"`
	EndXM   float64 `json:"endXM"`
	EndYM   float64 `json:"endYM"`
	EndZM   float64 `json:"endZM"`
	LengthM float64 `json:"lengthM"`
}

type fixedStructureRegisteredData struct {
	wireEnvelope
	StructureID string  `json:"structureId"`
	SiteCode    string  `json:"siteCode"`
	Kind        string  `json:"kind"`
	XM          float64 `json:"xM"`
	YM          float64 `json:"yM"`
	ZM          float64 `json:"zM"`
	WidthM      float64 `json:"widthM"`
	DepthM      float64 `json:"depthM"`
	HeightM     float64 `json:"heightM"`
	Label       string  `json:"label"`
}

type crossAisleRegisteredData struct {
	wireEnvelope
	ZoneID    string `json:"zoneId"`
	FromAisle string `json:"fromAisle"`
	ToAisle   string `json:"toAisle"`
	AtBay     string `json:"atBay"`
}

// siteWireData maps the Site aggregate's events (registration, role and
// transfer capability) to their wire DTOs; ok is false for any other event.
func siteWireData(env wireEnvelope, event shared.DomainEvent) (any, bool) {
	switch e := event.(type) {
	case shared.SiteRegistered:
		return siteRegisteredData{env, e.SiteCode, e.SiteName, e.SiteRole, string(e.GLN)}, true
	case shared.SiteRoleChanged:
		return siteRoleChangedData{env, e.SiteCode, e.SiteRole, e.PreviousSiteRole}, true
	case shared.SiteCapabilityChanged:
		return siteCapabilityChangedData{env, e.SiteCode, e.TransferOriginEnabled, e.TransferDestinationEnabled, e.CapabilityRevision}, true
	default:
		return nil, false
	}
}

// zoneWireData maps the Zone aggregate's events (registration and traffic
// mode) to their wire DTOs; ok is false for any other event.
func zoneWireData(env wireEnvelope, event shared.DomainEvent) (any, bool) {
	switch e := event.(type) {
	case shared.ZoneRegistered:
		return zoneRegisteredData{env, e.ZoneID, e.SiteCode, e.AreaCode, e.ZoneCode, string(e.TemperatureClass), e.Hazmat, string(e.GLN)}, true
	case shared.ZoneTrafficModeDeclared:
		return zoneTrafficModeDeclaredData{env, e.ZoneID, e.SiteCode, string(e.TrafficMode), string(e.PreviousTrafficMode), e.DeclaredAt}, true
	default:
		return nil, false
	}
}

// slotWireData maps the LocationSlot aggregate's events (registration and
// its additive attributes, the handling-unit declaration, the geometry
// update, the decommission and the bulk import that registers slots in
// batches) to their wire DTOs; ok is false for any other event.
func slotWireData(env wireEnvelope, event shared.DomainEvent) (any, bool) {
	switch e := event.(type) {
	case shared.LocationSlotRegistered:
		return locationSlotRegisteredData{env, e.LocationCode, e.AisleID, e.ZoneID, e.LocationType, e.Role, e.DockFlow, e.Activities, e.MaxWeightKg, e.MaxVolumeM3, string(e.HandlingUnit), string(e.GLN), string(e.SpotKind)}, true
	case shared.LocationSlotHandlingUnitDeclared:
		return locationSlotHandlingUnitDeclaredData{env, e.LocationCode, string(e.HandlingUnit), e.DeclaredAt}, true
	case shared.LocationSlotDecommissioned:
		return locationSlotDecommissionedData{env, e.LocationCode}, true
	case shared.LocationSlotTakenOutOfService:
		return locationSlotTakenOutOfServiceData{env, e.LocationCode, string(e.Reason), e.Since, e.ExpectedBackAt}, true
	case shared.LocationSlotReturnedToService:
		return locationSlotReturnedToServiceData{env, e.LocationCode, string(e.Reason), knownInstant(e.OutOfServiceSince), e.ReturnedAt}, true
	case shared.FacilityLayoutImported:
		return facilityLayoutImportedData{env, e.RowsSubmitted, e.SlotsImported, e.RowsRejected}, true
	case shared.LocationGeometryUpdated:
		return locationGeometryUpdatedData{env, e.LocationCode, e.XM, e.YM, e.ZM, e.WidthM, e.DepthM, e.HeightM, e.PickSequence}, true
	default:
		return nil, false
	}
}

// WireData maps a domain event to its JSON wire DTO: the value marshalled
// as the CloudEvent `data` (and as the log publisher's payload). An event
// type with no DTO is an error rather than a silent fallback to reflection
// over domain fields, so adding a domain event without defining its wire
// shape fails loudly.
func WireData(event shared.DomainEvent) (any, error) {
	env := envelopeOf(event)
	if data, ok := siteWireData(env, event); ok {
		return data, nil
	}
	if data, ok := zoneWireData(env, event); ok {
		return data, nil
	}
	if data, ok := slotWireData(env, event); ok {
		return data, nil
	}
	if data, ok := aisleAccessProfileWireData(env, event); ok {
		return data, nil
	}
	switch e := event.(type) {
	case shared.AisleRegistered:
		return aisleRegisteredData{env, e.AisleID, e.ZoneID, e.AisleCode, e.SequenceHint, string(e.Direction)}, nil
	case shared.LocationTypeRegistered:
		return locationTypeRegisteredData{env, e.LocationType, e.Role, e.MaxWeightKg, e.MaxVolumeM3}, nil
	case shared.PlacementRuleDefined:
		return placementRuleDefinedData{env, e.RuleID, e.LocationType, e.Effect, e.Predicate}, nil
	case shared.AisleGeometryUpdated:
		return aisleGeometryUpdatedData{env, e.AisleID, e.StartXM, e.StartYM, e.StartZM, e.EndXM, e.EndYM, e.EndZM, e.LengthM}, nil
	case shared.FixedStructureRegistered:
		return fixedStructureRegisteredData{env, e.StructureID, e.SiteCode, e.Kind, e.XM, e.YM, e.ZM, e.WidthM, e.DepthM, e.HeightM, e.Label}, nil
	case shared.CrossAisleRegistered:
		return crossAisleRegisteredData{env, e.ZoneID, e.FromAisle, e.ToAisle, e.AtBay}, nil
	default:
		return nil, fmt.Errorf("cloudevents: no wire DTO for domain event %T", event)
	}
}
