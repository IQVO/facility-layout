package usecases_test

import (
	"testing"

	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestTravelGraphViewCarriesTheZoneTrafficMode: the travel-graph read model
// carries who may work in the zone (ADR-0049), so a consumer reading the
// graph can tell a walker's zone from a robot's without a second request.
// A zone with no declared mode reads PEDESTRIAN, like everywhere else.
func TestTravelGraphViewCarriesTheZoneTrafficMode(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	declare := &usecases.DeclareZoneTrafficMode{Zones: h.zones, Events: h.publisher, Clock: h.clock}

	before, err := h.getZoneTravelGraph.Execute(h.ctx(), trafficZoneID)
	if err != nil {
		t.Fatal(err)
	}
	if before.TrafficMode != shared.TrafficModePedestrian {
		t.Fatalf("a zone without a declared mode reads %q, want PEDESTRIAN", before.TrafficMode)
	}

	if _, err := declare.Execute(h.ctx(), trafficZoneID, "ROBOT_ONLY"); err != nil {
		t.Fatal(err)
	}
	after, err := h.getZoneTravelGraph.Execute(h.ctx(), trafficZoneID)
	if err != nil {
		t.Fatal(err)
	}
	if after.TrafficMode != shared.TrafficModeRobotOnly {
		t.Fatalf("after the declaration the view reads %q, want ROBOT_ONLY", after.TrafficMode)
	}
}
