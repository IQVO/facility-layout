package usecases_test

import (
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// mustDeclareProfile stores an access profile on a seeded aisle through the
// aggregate and its own write path, the way the declaration use case does.
func (h *harness) mustDeclareProfile(aisleID string, p aisle.AccessProfile) {
	h.t.Helper()
	a, err := h.aisles.FindByID(h.ctx(), aisleID)
	if err != nil || a == nil {
		h.t.Fatalf("finding aisle %s: %v", aisleID, err)
	}
	if _, err := a.DeclareAccessProfile(p); err != nil {
		h.t.Fatalf("declaring the profile on %s: %v", aisleID, err)
	}
	if err := h.aisles.SaveAccessProfile(h.ctx(), a); err != nil {
		h.t.Fatalf("saving the profile on %s: %v", aisleID, err)
	}
}

var highRack = aisle.AccessProfile{
	Default: shared.AccessClassLiftLow,
	Levels:  map[string]shared.AccessClass{"01": shared.AccessClassFloor, "06": shared.AccessClassLiftHigh},
}

// TestGetLocationClassificationResolvesTheAccessClass pins the rule written
// in ADR 0054: the class of a location is levelAccess[level] ?? accessClass,
// FLOOR is reported when declared, and an aisle without a profile (or a
// level the profile does not cover) reports none.
func TestGetLocationClassificationResolvesTheAccessClass(t *testing.T) {
	cases := []struct {
		name    string
		profile aisle.AccessProfile
		code    string
		want    shared.AccessClass
	}{
		{"no profile reports none", aisle.AccessProfile{}, "WH1-STOR-AMB-A07-03-02-B", ""},
		{"the level entry wins over the default", highRack, "WH1-STOR-AMB-A07-03-06-A", shared.AccessClassLiftHigh},
		{"FLOOR is reported when the level declares it", highRack, "WH1-STOR-AMB-A07-03-01-A", shared.AccessClassFloor},
		{"a level without an entry takes the default", highRack, "WH1-STOR-AMB-A07-03-02-B", shared.AccessClassLiftLow},
		{"levels only: a covered level", aisle.AccessProfile{Levels: map[string]shared.AccessClass{"02": shared.AccessClassStep}}, "WH1-STOR-AMB-A07-03-02-B", shared.AccessClassStep},
		{"levels only: an uncovered level reports none", aisle.AccessProfile{Levels: map[string]shared.AccessClass{"02": shared.AccessClassStep}}, "WH1-STOR-AMB-A07-03-01-A", ""},
		{"a default of FLOOR is reported", aisle.AccessProfile{Default: shared.AccessClassFloor}, "WH1-STOR-AMB-A07-03-02-B", shared.AccessClassFloor},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.seedAmbientAisle()
			for _, code := range []string{"WH1-STOR-AMB-A07-03-01-A", "WH1-STOR-AMB-A07-03-02-B", "WH1-STOR-AMB-A07-03-06-A"} {
				h.mustRegisterSlot(code, placement.PalletRack)
			}
			h.mustDeclareProfile("WH1-STOR-AMB-A07", tc.profile)

			got, err := h.getLocationClassification.Execute(h.ctx(), mustCode(t, tc.code))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.AccessClass != tc.want {
				t.Fatalf("access class of %s = %q, want %q", tc.code, got.AccessClass, tc.want)
			}
			if got.Zone == nil || got.Zone.ID() != "WH1-STOR-AMB" {
				t.Fatalf("the zone attributes are still resolved: %+v", got.Zone)
			}
		})
	}
}

// TestGetLocationClassificationProfileIsPerAisle: a neighbour aisle's
// profile never leaks into this slot's answer.
func TestGetLocationClassificationProfileIsPerAisle(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.mustRegisterAisle("WH1-STOR-AMB", "A09", 9, shared.TwoWay)
	h.mustRegisterSlot("WH1-STOR-AMB-A07-03-02-B", placement.PalletRack)
	h.mustRegisterSlot("WH1-STOR-AMB-A09-03-02-B", placement.PalletRack)
	h.mustDeclareProfile("WH1-STOR-AMB-A09", aisle.AccessProfile{Default: shared.AccessClassVNA})

	for code, want := range map[string]shared.AccessClass{
		"WH1-STOR-AMB-A07-03-02-B": "",
		"WH1-STOR-AMB-A09-03-02-B": shared.AccessClassVNA,
	} {
		got, err := h.getLocationClassification.Execute(h.ctx(), mustCode(t, code))
		if err != nil {
			t.Fatal(err)
		}
		if got.AccessClass != want {
			t.Fatalf("%s: access class %q, want %q", code, got.AccessClass, want)
		}
	}
}

// TestGetZoneGridColumnsCarryTheAislesProfile: every (aisle, bay) column
// carries a copy of its aisle's profile; an aisle without one carries the
// zero profile.
func TestGetZoneGridColumnsCarryTheAislesProfile(t *testing.T) {
	h := seedDrawableSite(t)
	h.mustDeclareProfile("WH1-STOR-AMB-A07", highRack)

	grid, err := h.getZoneGrid.Execute(h.ctx(), "WH1-STOR-AMB")
	if err != nil {
		t.Fatal(err)
	}
	if len(grid.Columns) != 2 {
		t.Fatalf("expected the two seeded columns, got %+v", grid.Columns)
	}
	a07, a09 := grid.Columns[0], grid.Columns[1]
	if a07.AisleCode != "A07" || !a07.AccessProfile.Equal(highRack) {
		t.Fatalf("A07 column profile = %+v, want %+v", a07.AccessProfile, highRack)
	}
	if a09.AisleCode != "A09" || !a09.AccessProfile.IsEmpty() {
		t.Fatalf("A09 never declared a profile, column carries %+v", a09.AccessProfile)
	}
	// The column holds a copy: editing it does not reach the stored aisle.
	a07.AccessProfile.Levels["01"] = shared.AccessClassVNA
	again, err := h.aisles.FindByID(h.ctx(), "WH1-STOR-AMB-A07")
	if err != nil {
		t.Fatal(err)
	}
	if again.AccessProfile().Levels["01"] != shared.AccessClassFloor {
		t.Fatal("a caller edit of the grid column reached the stored aisle")
	}
}
