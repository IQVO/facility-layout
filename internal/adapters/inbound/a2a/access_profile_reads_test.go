package a2a

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

func (h *harness) layoutJSON(t *testing.T) []byte {
	t.Helper()
	layout, err := h.deps.GetSiteLayout.Execute(h.ctx(), "WH1")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(toSiteLayoutDTO(layout))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestSiteLayoutSkillWithoutAProfileIsByteIdenticalToBefore: the site_layout
// skill answers, for aisles that never declared a profile, the exact bytes it
// answered before the profile existed (fixture captured from the code before
// the change). No skill was added, so the agent card stays as it is.
func TestSiteLayoutSkillWithoutAProfileIsByteIdenticalToBefore(t *testing.T) {
	h := newHarness(t)
	h.seedDrawableSite()
	raw, err := os.ReadFile("testdata/legacy_reads/site_layout.json")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(h.layoutJSON(t)), strings.TrimSpace(string(raw)); got != want {
		t.Fatalf("site_layout changed for aisles without a profile\n got: %s\nwant: %s", got, want)
	}
}

// layoutAisles lists every aisle entry of the skill's answer, by aisle id.
func layoutAisles(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var body struct {
		Zones []struct {
			Aisles []json.RawMessage `json:"aisles"`
		} `json:"zones"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]json.RawMessage{}
	for _, z := range body.Zones {
		for _, item := range z.Aisles {
			var id struct {
				AisleID string `json:"aisleId"`
			}
			if err := json.Unmarshal(item, &id); err != nil {
				t.Fatal(err)
			}
			out[id.AisleID] = item
		}
	}
	return out
}

// TestSiteLayoutSkillCarriesTheAisleProfile: each aisle shows its optional
// accessClass and levelAccess, omitted when it declares none.
func TestSiteLayoutSkillCarriesTheAisleProfile(t *testing.T) {
	h := newHarness(t)
	h.seedDrawableSite()
	repo := h.deps.GetSiteLayout.Aisles
	a, err := repo.FindByID(h.ctx(), "WH1-STOR-AMB-A07")
	if err != nil || a == nil {
		t.Fatalf("finding the aisle: %v", err)
	}
	if _, err := a.DeclareAccessProfile(aisle.AccessProfile{
		Default: shared.AccessClassLiftLow,
		Levels:  map[string]shared.AccessClass{"01": shared.AccessClassFloor, "06": shared.AccessClassLiftHigh},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveAccessProfile(h.ctx(), a); err != nil {
		t.Fatal(err)
	}

	aisles := layoutAisles(t, h.layoutJSON(t))
	if len(aisles) != 3 {
		t.Fatalf("expected 3 aisles, saw %d", len(aisles))
	}
	var a07 struct {
		AccessClass string            `json:"accessClass"`
		LevelAccess map[string]string `json:"levelAccess"`
	}
	if err := json.Unmarshal(aisles["WH1-STOR-AMB-A07"], &a07); err != nil {
		t.Fatal(err)
	}
	if a07.AccessClass != "LIFT_LOW" || len(a07.LevelAccess) != 2 || a07.LevelAccess["01"] != "FLOOR" || a07.LevelAccess["06"] != "LIFT_HIGH" {
		t.Fatalf("A07 lacks its profile: %s", string(aisles["WH1-STOR-AMB-A07"]))
	}
	for id, item := range aisles {
		if id != "WH1-STOR-AMB-A07" && (strings.Contains(string(item), "accessClass") || strings.Contains(string(item), "levelAccess")) {
			t.Fatalf("%s never declared a profile: %s", id, string(item))
		}
	}
}
