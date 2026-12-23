package cloudevents

import (
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// The wire shape of the aisle access profile declaration (ADR-0054). Kept
// apart from wire.go, which sits near the fleet's 300 code-line cap.

// aisleAccessProfileDeclaredData is a full-state replacement: a consumer
// replaces what it holds for aisleId. AccessClass is omitted when the aisle
// has no default and LevelAccess when it names no level, so an event with
// neither means the requirement was cleared. Go sorts the map keys, so the
// bytes are stable.
type aisleAccessProfileDeclaredData struct {
	wireEnvelope
	AisleID     string            `json:"aisleId"`
	ZoneID      string            `json:"zoneId"`
	SiteCode    string            `json:"siteCode"`
	AccessClass string            `json:"accessClass,omitempty"`
	LevelAccess map[string]string `json:"levelAccess,omitempty"`
	DeclaredAt  time.Time         `json:"declaredAt"`
}

// aisleAccessProfileWireData maps the declaration event to its wire DTO; ok
// is false for any other event.
func aisleAccessProfileWireData(env wireEnvelope, event shared.DomainEvent) (any, bool) {
	e, ok := event.(shared.AisleAccessProfileDeclared)
	if !ok {
		return nil, false
	}
	var levels map[string]string
	if len(e.LevelAccess) > 0 {
		levels = make(map[string]string, len(e.LevelAccess))
		for level, class := range e.LevelAccess {
			levels[level] = string(class)
		}
	}
	return aisleAccessProfileDeclaredData{env, e.AisleID, e.ZoneID, e.SiteCode, string(e.AccessClass), levels, e.DeclaredAt}, true
}
