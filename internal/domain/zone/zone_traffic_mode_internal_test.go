package zone

import (
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestNewZoneStoresPedestrianMode pins that NewZone sets PEDESTRIAN on the
// STORED field, not only through the accessor. TrafficMode() supplies the
// default for "", so from outside the package a NewZone that forgot the
// default is indistinguishable from one that set it. Internal test on
// purpose: the field is the invariant, the accessor is the safety net.
func TestNewZoneStoresPedestrianMode(t *testing.T) {
	z, err := NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
	if err != nil {
		t.Fatalf("NewZone: %v", err)
	}
	if z.trafficMode != shared.TrafficModePedestrian {
		t.Fatalf("NewZone stored trafficMode %q, want PEDESTRIAN (the default belongs on the field, the accessor is the safety net)", z.trafficMode)
	}
}
