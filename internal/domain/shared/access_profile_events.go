package shared

import "time"

// AisleAccessProfileDeclared: an aisle's access profile (ADR-0054) was set,
// changed or cleared after registration. AisleRegistered carries no profile,
// so this is the one event that announces one. It is a full-state
// replacement: a consumer replaces what it holds for AisleID, and an event
// with neither AccessClass nor LevelAccess means the requirement was removed.
// It lives in its own file because events.go sits at the fleet's 300
// code-line cap for a production file.
type AisleAccessProfileDeclared struct {
	base
	AisleID  string
	ZoneID   string
	SiteCode string
	// AccessClass is the class of every level LevelAccess does not name;
	// empty when the aisle has no default.
	AccessClass AccessClass
	// LevelAccess maps a level segment to its class; empty when the aisle
	// names no level. The event owns this map.
	LevelAccess map[string]AccessClass
	DeclaredAt  time.Time
}

// NewAisleAccessProfileDeclared builds an AisleAccessProfileDeclared event;
// DeclaredAt equals the occurrence instant. The level map is copied, so the
// caller keeps no handle on what was announced.
func NewAisleAccessProfileDeclared(occurredAt time.Time, aisleID, zoneID, siteCode string, accessClass AccessClass, levelAccess map[string]AccessClass) AisleAccessProfileDeclared {
	var levels map[string]AccessClass
	if len(levelAccess) > 0 {
		levels = make(map[string]AccessClass, len(levelAccess))
		for level, class := range levelAccess {
			levels[level] = class
		}
	}
	return AisleAccessProfileDeclared{
		base:        newBase("aisle", "AisleAccessProfileDeclared", occurredAt),
		AisleID:     aisleID,
		ZoneID:      zoneID,
		SiteCode:    siteCode,
		AccessClass: accessClass,
		LevelAccess: levels,
		DeclaredAt:  occurredAt,
	}
}
