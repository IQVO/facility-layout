package zone_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// propZoneHarness drives one zone and its model side by side, one method per action.
type propZoneHarness struct {
	z       *zone.Zone
	mode    shared.TrafficMode
	bay     float64
	level   float64
	retired bool
}

func (h *propZoneHarness) declare(t *rapid.T) {
	modes := []shared.TrafficMode{"PEDESTRIAN", "ROBOT_ONLY", "SHARED", "", "pedestrian", "FORKLIFT"}
	m := rapid.SampledFrom(modes).Draw(t, "mode")
	previous, err := h.z.DeclareTrafficMode(m)
	_, invalid := shared.ParseTrafficMode(string(m))
	switch {
	case h.retired:
		if !errors.Is(err, zone.ErrZoneDecommissioned) {
			t.Fatalf("declare on a retired zone: %v", err)
		}
	case invalid != nil:
		if !errors.Is(err, shared.ErrUnknownTrafficMode) {
			t.Fatalf("declare %q: %v", m, err)
		}
	default:
		if err != nil || previous != h.mode {
			t.Fatalf("declare %q: previous %q (want %q), err %v", m, previous, h.mode, err)
		}
		h.mode = m
	}
}

func (h *propZoneHarness) pitch(t *rapid.T) {
	b, l := rapid.Float64Range(-2, 5).Draw(t, "bay"), rapid.Float64Range(-2, 5).Draw(t, "level")
	err := h.z.SetPitch(b, l)
	if b > 0 && l > 0 {
		if err != nil {
			t.Fatalf("SetPitch(%v,%v): %v", b, l, err)
		}
		h.bay, h.level = b, l
		return
	}
	if !errors.Is(err, zone.ErrInvalidPitch) {
		t.Fatalf("SetPitch(%v,%v): %v", b, l, err)
	}
}

func (h *propZoneHarness) decommission(t *rapid.T) {
	err := h.z.Decommission()
	if h.retired != errors.Is(err, zone.ErrAlreadyDecommissioned) || (!h.retired && err != nil) {
		t.Fatalf("Decommission (already retired %v): %v", h.retired, err)
	}
	h.retired = true
}

func (h *propZoneHarness) check(t *rapid.T) {
	z := h.z
	if z.TrafficMode() != h.mode || z.BayPitchM() != h.bay || z.LevelPitchM() != h.level || z.IsActive() == h.retired {
		t.Fatalf("zone: mode %q pitches %v/%v active %v; model %q %v/%v retired %v", z.TrafficMode(), z.BayPitchM(), z.LevelPitchM(), z.IsActive(), h.mode, h.bay, h.level, h.retired)
	}
}

// TestZoneTrafficModeAndPitchProp: over any sequence of declarations, a new zone is PEDESTRIAN; a declaration
// returns the mode the zone had and sets the new one, a repeat is a no-op, an unknown mode or a decommissioned
// zone is refused and changes nothing; a pitch is accepted only when both values are positive and otherwise
// the previous (or default) pitch stays; the zone id is the site/area/zone join.
func TestZoneTrafficModeAndPitchProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		z, err := zone.NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
		if err != nil {
			t.Fatalf("NewZone: %v", err)
		}
		if z.ID() != "WH1-STOR-AMB" {
			t.Fatalf("zone id %q", z.ID())
		}
		h := &propZoneHarness{z: z, mode: shared.TrafficModePedestrian, bay: zone.DefaultBayPitchM, level: zone.DefaultLevelPitchM}
		h.check(t)
		t.Repeat(map[string]func(*rapid.T){
			"declare": h.declare, "pitch": h.pitch, "decommission": h.decommission, "": h.check,
		})
	})
}
