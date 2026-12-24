package mcp

import (
	"encoding/json"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/application/usecases"
)

// TestZoneReadsCarryTheTrafficMode: the read tools that return a zone — the
// site layout, the zone grid and the travel graph — carry who may work in
// the zone (ADR-0049) as the optional trafficMode, omitted when the zone is
// PEDESTRIAN so every tool answer for a zone that existed before the field
// is byte-identical to before. No tool was added: the surface stays
// read-only.
func TestZoneReadsCarryTheTrafficMode(t *testing.T) {
	h := newHarness(t)
	h.seedDrawableSite()
	declare := &usecases.DeclareZoneTrafficMode{Zones: h.deps.GetZoneGrid.Zones, Events: events.NewBufferedPublisher(), Clock: h.registerZone.Clock}
	if _, err := declare.Execute(h.ctx(), "WH1-STOR-AMB", "ROBOT_ONLY"); err != nil {
		t.Fatal(err)
	}

	layout, err := h.deps.getSiteLayout(h.ctx(), siteLayoutInput{SiteCode: "WH1"})
	if err != nil {
		t.Fatal(err)
	}
	modes := map[string]string{}
	for _, z := range layout.Zones {
		raw, err := json.Marshal(z)
		if err != nil {
			t.Fatal(err)
		}
		modes[z.ZoneID] = trafficModeOf(t, raw)
	}
	if modes["WH1-STOR-AMB"] != "ROBOT_ONLY" || modes["WH1-RCV-AMB"] != "" {
		t.Fatalf("layout zone trafficMode = %v, want ROBOT_ONLY on STOR and none on RCV", modes)
	}

	for _, tc := range []struct {
		zoneID string
		want   string
	}{{"WH1-STOR-AMB", "ROBOT_ONLY"}, {"WH1-RCV-AMB", ""}} {
		grid, err := h.deps.getZoneGrid(h.ctx(), zoneGridInput{ZoneID: tc.zoneID})
		if err != nil {
			t.Fatal(err)
		}
		graph, err := h.deps.getZoneTravelGraph(h.ctx(), zoneTravelGraphInput{ZoneID: tc.zoneID})
		if err != nil {
			t.Fatal(err)
		}
		gridJSON, _ := json.Marshal(grid)
		graphJSON, _ := json.Marshal(graph)
		if got := trafficModeOf(t, gridJSON); got != tc.want {
			t.Errorf("get_zone_grid(%s) trafficMode = %q, want %q", tc.zoneID, got, tc.want)
		}
		if got := trafficModeOf(t, graphJSON); got != tc.want {
			t.Errorf("get_zone_travel_graph(%s) trafficMode = %q, want %q", tc.zoneID, got, tc.want)
		}
	}
}

// trafficModeOf reads the optional trafficMode of a tool answer's JSON.
func trafficModeOf(t *testing.T, raw []byte) string {
	t.Helper()
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("tool answer is not a JSON object (%v): %s", err, string(raw))
	}
	v, ok := body["trafficMode"]
	if !ok {
		return ""
	}
	var mode string
	if err := json.Unmarshal(v, &mode); err != nil {
		t.Fatalf("trafficMode is %s, want a string", string(v))
	}
	return mode
}
