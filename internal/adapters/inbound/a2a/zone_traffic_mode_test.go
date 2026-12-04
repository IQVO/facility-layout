package a2a

import (
	"encoding/json"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/application/usecases"
)

// TestSiteLayoutSkillCarriesTheTrafficMode: the site_layout skill's zones
// carry who may work in the zone (ADR-0049) as the optional trafficMode,
// omitted when the zone is PEDESTRIAN, mirroring the REST zone and the MCP
// get_site_layout tool. No skill was added: the agent stays read-only.
func TestSiteLayoutSkillCarriesTheTrafficMode(t *testing.T) {
	h := newHarness(t)
	h.seedDrawableSite()
	declare := &usecases.DeclareZoneTrafficMode{Zones: h.deps.GetSiteLayout.Zones, Events: events.NewBufferedPublisher(), Clock: h.registerZone.Clock}
	if _, err := declare.Execute(h.ctx(), "WH1-STOR-AMB", "SHARED"); err != nil {
		t.Fatal(err)
	}

	layout, err := h.deps.GetSiteLayout.Execute(h.ctx(), "WH1")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(toSiteLayoutDTO(layout))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Zones []map[string]json.RawMessage `json:"zones"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	modes := map[string]string{}
	for _, z := range body.Zones {
		modes[string(z["zoneId"])] = string(z["trafficMode"])
	}
	if modes[`"WH1-STOR-AMB"`] != `"SHARED"` || modes[`"WH1-RCV-AMB"`] != "" {
		t.Fatalf("zone trafficMode = %v, want SHARED on STOR and none on RCV", modes)
	}
}
