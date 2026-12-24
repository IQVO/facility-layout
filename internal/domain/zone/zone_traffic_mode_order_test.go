package zone_test

import (
	"errors"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// TestZoneDeclareTrafficMode_DecommissionedRefusesBeforeTheModeIsParsed pins
// the rule order: a Decommissioned zone refuses FIRST, whatever the mode is,
// even a mode that would itself be refused. A decommissioned test that
// declares a valid mode cannot tell the two guards apart.
func TestZoneDeclareTrafficMode_DecommissionedRefusesBeforeTheModeIsParsed(t *testing.T) {
	z := mustNewAmbientZone(t)
	if err := z.Decommission(); err != nil {
		t.Fatalf("decommission: %v", err)
	}
	_, err := z.DeclareTrafficMode("MIXED")
	if !errors.Is(err, zone.ErrZoneDecommissioned) {
		t.Fatalf("a decommissioned zone must refuse with ErrZoneDecommissioned before the mode is parsed, got %v", err)
	}
	if got := z.TrafficMode(); got != "PEDESTRIAN" {
		t.Fatalf("a refused declaration must leave the mode alone, got %q", got)
	}
}
