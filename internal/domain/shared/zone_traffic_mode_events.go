package shared

import "time"

// ZoneTrafficModeDeclared: a zone's traffic mode (PEDESTRIAN/ROBOT_ONLY/
// SHARED) was set or changed after registration (ADR-0049). A zone is
// registered PEDESTRIAN, so ZoneRegistered carries no mode and this is
// the one event that announces one. It lives in its own file because
// events.go sits at the fleet's 300 code-line cap for a production file.
type ZoneTrafficModeDeclared struct {
	base
	ZoneID              string
	SiteCode            string
	TrafficMode         TrafficMode
	PreviousTrafficMode TrafficMode
	DeclaredAt          time.Time
}

// NewZoneTrafficModeDeclared builds a ZoneTrafficModeDeclared event;
// DeclaredAt equals the occurrence instant.
func NewZoneTrafficModeDeclared(occurredAt time.Time, zoneID, siteCode string, trafficMode, previousTrafficMode TrafficMode) ZoneTrafficModeDeclared {
	return ZoneTrafficModeDeclared{
		base:                newBase("zone", "ZoneTrafficModeDeclared", occurredAt),
		ZoneID:              zoneID,
		SiteCode:            siteCode,
		TrafficMode:         trafficMode,
		PreviousTrafficMode: previousTrafficMode,
		DeclaredAt:          occurredAt,
	}
}
