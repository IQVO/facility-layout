package http_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

const (
	readsProfile = `{"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","06":"LIFT_HIGH"}}`
	readsA07Path = "/zones/WH1-STOR-AMB/aisles/A07/access-profile"
)

// legacyReads are the read paths that show an aisle or its classification,
// each with the body it answered before the access profile existed.
var legacyReads = []struct{ name, path string }{
	{"zone_grid", "/zones/WH1-STOR-AMB/grid"},
	{"site_layout", "/sites/WH1/layout"},
	{"classification", "/locations/WH1-STOR-AMB-A07-03-02-B/classification"},
	{"aisle_list", "/zones/WH1-STOR-AMB/aisles"},
}

func legacyBody(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/legacy_reads/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

// TestReadsWithoutAProfileAreByteIdenticalToBefore: on a site whose aisles
// never declared a profile, every read surface answers the exact bytes it
// answered before the profile existed (fixtures captured from the code
// before the change); declaring a profile and clearing it again returns to
// the same bytes.
func TestReadsWithoutAProfileAreByteIdenticalToBefore(t *testing.T) {
	ts := seedDrawableSite(t)
	check := func(stage string) {
		for _, read := range legacyReads {
			got := strings.TrimSpace(string(ts.do(http.MethodGet, read.path, nil).assertStatus(t, http.StatusOK).body))
			if want := legacyBody(t, read.name); got != want {
				t.Fatalf("%s: GET %s changed for an aisle without a profile\n got: %s\nwant: %s", stage, read.path, got, want)
			}
		}
	}
	check("never declared")
	ts.doRaw(http.MethodPut, readsA07Path, readsProfile).assertStatus(t, http.StatusOK)
	ts.doRaw(http.MethodPut, readsA07Path, `{}`).assertStatus(t, http.StatusOK)
	check("declared then cleared")
}

type profileColumn struct {
	AisleID     string            `json:"aisleId"`
	AccessClass *string           `json:"accessClass"`
	LevelAccess map[string]string `json:"levelAccess"`
}

// TestZoneGridColumnsCarryTheProfile: each (aisle, bay) column carries its
// aisle's optional profile; an aisle without one has neither key.
func TestZoneGridColumnsCarryTheProfile(t *testing.T) {
	ts := seedDrawableSite(t)
	ts.doRaw(http.MethodPut, readsA07Path, readsProfile).assertStatus(t, http.StatusOK)

	res := ts.do(http.MethodGet, "/zones/WH1-STOR-AMB/grid", nil).assertStatus(t, http.StatusOK)

	var grid struct {
		Columns []json.RawMessage `json:"columns"`
	}
	res.decode(t, &grid)
	if len(grid.Columns) != 2 {
		t.Fatalf("expected 2 columns, got %s", string(res.body))
	}
	var a07 profileColumn
	if err := json.Unmarshal(grid.Columns[0], &a07); err != nil {
		t.Fatal(err)
	}
	if a07.AisleID != "WH1-STOR-AMB-A07" || a07.AccessClass == nil || *a07.AccessClass != "LIFT_LOW" ||
		len(a07.LevelAccess) != 2 || a07.LevelAccess["01"] != "FLOOR" || a07.LevelAccess["06"] != "LIFT_HIGH" {
		t.Fatalf("the A07 column does not carry its profile: %s", string(grid.Columns[0]))
	}
	if strings.Contains(string(grid.Columns[1]), "accessClass") || strings.Contains(string(grid.Columns[1]), "levelAccess") {
		t.Fatalf("the A09 column never declared a profile and must carry neither key: %s", string(grid.Columns[1]))
	}
}

// TestSiteLayoutAislesCarryTheProfile: the AisleLayout inside the site
// layout shows the profile like the aisle reads do.
func TestSiteLayoutAislesCarryTheProfile(t *testing.T) {
	ts := seedDrawableSite(t)
	ts.doRaw(http.MethodPut, readsA07Path, readsProfile).assertStatus(t, http.StatusOK)

	res := ts.do(http.MethodGet, "/sites/WH1/layout", nil).assertStatus(t, http.StatusOK)

	var layout struct {
		Zones []struct {
			Aisles []json.RawMessage `json:"aisles"`
		} `json:"zones"`
	}
	res.decode(t, &layout)
	seen := 0
	for _, z := range layout.Zones {
		for _, raw := range z.Aisles {
			var a profileColumn
			if err := json.Unmarshal(raw, &a); err != nil {
				t.Fatal(err)
			}
			seen++
			if a.AisleID == "WH1-STOR-AMB-A07" {
				if a.AccessClass == nil || *a.AccessClass != "LIFT_LOW" || a.LevelAccess["06"] != "LIFT_HIGH" {
					t.Fatalf("A07 in the layout lacks its profile: %s", string(raw))
				}
				continue
			}
			if strings.Contains(string(raw), "accessClass") || strings.Contains(string(raw), "levelAccess") {
				t.Fatalf("%s never declared a profile: %s", a.AisleID, string(raw))
			}
		}
	}
	if seen != 3 {
		t.Fatalf("expected 3 aisles in the layout, saw %d", seen)
	}
}

// TestClassificationReportsTheResolvedAccessClass: levelAccess[level] ??
// accessClass, FLOOR when declared, nothing (key omitted) when not.
func TestClassificationReportsTheResolvedAccessClass(t *testing.T) {
	ts := seedDrawableSite(t)
	ts.seedSlot("WH1-STOR-AMB-A07-03-06-A", "PalletRack")
	ts.doRaw(http.MethodPut, readsA07Path, readsProfile).assertStatus(t, http.StatusOK)

	for _, tc := range []struct {
		code string
		want string // "" = key omitted
	}{
		{"WH1-STOR-AMB-A07-03-01-A", "FLOOR"},
		{"WH1-STOR-AMB-A07-03-02-B", "LIFT_LOW"},
		{"WH1-STOR-AMB-A07-03-06-A", "LIFT_HIGH"},
		{"WH1-STOR-AMB-A09-01-01-A", ""},
	} {
		res := ts.do(http.MethodGet, "/locations/"+tc.code+"/classification", nil).assertStatus(t, http.StatusOK)
		var raw map[string]json.RawMessage
		res.decode(t, &raw)
		got, present := raw["accessClass"]
		if tc.want == "" {
			if present {
				t.Fatalf("%s has no declared class and the key must be omitted: %s", tc.code, string(res.body))
			}
		} else if string(got) != `"`+tc.want+`"` {
			t.Fatalf("%s accessClass = %s, want %q: %s", tc.code, string(got), tc.want, string(res.body))
		}
		for _, key := range []string{"hazmat", "temperatureClass"} {
			if _, ok := raw[key]; !ok {
				t.Fatalf("%s: the zone attribute %q is still answered: %s", tc.code, key, string(res.body))
			}
		}
	}
}
