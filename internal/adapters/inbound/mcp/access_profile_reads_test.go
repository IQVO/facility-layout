package mcp

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// declareProfile stores an access profile on a seeded aisle the way the
// declaration use case does: through the aggregate and its own write path.
func (h *harness) declareProfile(aisleID string, p aisle.AccessProfile) {
	h.t.Helper()
	repo := h.deps.GetZoneGrid.Aisles
	a, err := repo.FindByID(h.ctx(), aisleID)
	if err != nil || a == nil {
		h.t.Fatalf("finding aisle %s: %v", aisleID, err)
	}
	if _, err := a.DeclareAccessProfile(p); err != nil {
		h.t.Fatal(err)
	}
	if err := repo.SaveAccessProfile(h.ctx(), a); err != nil {
		h.t.Fatal(err)
	}
}

var toolProfile = aisle.AccessProfile{
	Default: shared.AccessClassLiftLow,
	Levels:  map[string]shared.AccessClass{"01": shared.AccessClassFloor, "06": shared.AccessClassLiftHigh},
}

func legacyTool(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/legacy_reads/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

// TestToolAnswersWithoutAProfileAreByteIdenticalToBefore: get_site_layout and
// get_zone_grid answer, for a site whose aisles never declared a profile,
// the exact bytes they answered before the profile existed (fixtures
// captured from the code before the change). No tool was added or changed
// in name, flags or authority, so the registry goldens stay as they are.
func TestToolAnswersWithoutAProfileAreByteIdenticalToBefore(t *testing.T) {
	h := newHarness(t)
	h.seedDrawableSite()
	layout, err := h.deps.getSiteLayout(h.ctx(), siteLayoutInput{SiteCode: "WH1"})
	if err != nil {
		t.Fatal(err)
	}
	grid, err := h.deps.getZoneGrid(h.ctx(), zoneGridInput{ZoneID: "WH1-STOR-AMB"})
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"get_site_layout": layout, "get_zone_grid": grid} {
		got, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if want := legacyTool(t, name); string(got) != want {
			t.Fatalf("%s changed for aisles without a profile\n got: %s\nwant: %s", name, got, want)
		}
	}
}

// checkProfiles asserts that A07 carries the declared profile and every other
// aisle entry (layout aisle or grid column) carries neither key.
func checkProfiles(t *testing.T, tool string, items []json.RawMessage, wantCount int) {
	t.Helper()
	if len(items) != wantCount {
		t.Fatalf("%s: %d aisle entries, want %d", tool, len(items), wantCount)
	}
	for _, item := range items {
		var a struct {
			AisleID     string            `json:"aisleId"`
			AccessClass string            `json:"accessClass"`
			LevelAccess map[string]string `json:"levelAccess"`
		}
		if err := json.Unmarshal(item, &a); err != nil {
			t.Fatal(err)
		}
		if a.AisleID != "WH1-STOR-AMB-A07" {
			if strings.Contains(string(item), "accessClass") || strings.Contains(string(item), "levelAccess") {
				t.Fatalf("%s: %s never declared a profile and must carry neither key: %s", tool, a.AisleID, string(item))
			}
			continue
		}
		if a.AccessClass != "LIFT_LOW" || len(a.LevelAccess) != 2 || a.LevelAccess["01"] != "FLOOR" || a.LevelAccess["06"] != "LIFT_HIGH" {
			t.Fatalf("%s: A07 lacks its profile: %s", tool, string(item))
		}
	}
}

// TestToolsCarryTheAisleProfile: get_site_layout's aisles and get_zone_grid's
// columns carry the optional accessClass and levelAccess, omitted when the
// aisle declares none.
func TestToolsCarryTheAisleProfile(t *testing.T) {
	h := newHarness(t)
	h.seedDrawableSite()
	h.declareProfile("WH1-STOR-AMB-A07", toolProfile)

	layout, err := h.deps.getSiteLayout(h.ctx(), siteLayoutInput{SiteCode: "WH1"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(layout)
	var lbody struct {
		Zones []struct {
			Aisles []json.RawMessage `json:"aisles"`
		} `json:"zones"`
	}
	if err := json.Unmarshal(raw, &lbody); err != nil {
		t.Fatal(err)
	}
	var aisles []json.RawMessage
	for _, z := range lbody.Zones {
		aisles = append(aisles, z.Aisles...)
	}
	checkProfiles(t, "get_site_layout", aisles, 3)

	grid, err := h.deps.getZoneGrid(h.ctx(), zoneGridInput{ZoneID: "WH1-STOR-AMB"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(grid)
	var gbody struct {
		Columns []json.RawMessage `json:"columns"`
	}
	if err := json.Unmarshal(raw, &gbody); err != nil {
		t.Fatal(err)
	}
	checkProfiles(t, "get_zone_grid", gbody.Columns, 2)
}
