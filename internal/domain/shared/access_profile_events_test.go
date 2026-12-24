package shared_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

func TestAisleAccessProfileDeclaredCarriesIdentityProfileAndInstant(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	levels := map[string]shared.AccessClass{"01": shared.AccessClassFloor, "06": shared.AccessClassLiftHigh}
	e := shared.NewAisleAccessProfileDeclared(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", shared.AccessClassLiftLow, levels)
	if e.EventName() != "AisleAccessProfileDeclared" ||
		e.EventType() != "com.warehouse.wms.facility-layout.aisle.AisleAccessProfileDeclared" {
		t.Fatalf("name/type = %q / %q", e.EventName(), e.EventType())
	}
	if e.AisleID != "WH1-STOR-AMB-A07" || e.ZoneID != "WH1-STOR-AMB" || e.SiteCode != "WH1" {
		t.Fatalf("identity = %q / %q / %q", e.AisleID, e.ZoneID, e.SiteCode)
	}
	if e.AccessClass != shared.AccessClassLiftLow || len(e.LevelAccess) != 2 ||
		e.LevelAccess["01"] != shared.AccessClassFloor || e.LevelAccess["06"] != shared.AccessClassLiftHigh {
		t.Fatalf("profile = %q / %v", e.AccessClass, e.LevelAccess)
	}
	if !e.DeclaredAt.Equal(at) || !e.OccurredAt().Equal(at) {
		t.Fatalf("declaredAt=%v occurredAt=%v want %v", e.DeclaredAt, e.OccurredAt(), at)
	}
}

// The event is a fact: a caller that keeps and edits the map it passed in
// must not rewrite what was announced.
func TestAisleAccessProfileDeclaredOwnsItsLevelMap(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	levels := map[string]shared.AccessClass{"01": shared.AccessClassFloor}
	e := shared.NewAisleAccessProfileDeclared(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", "", levels)
	levels["01"] = shared.AccessClassVNA
	levels["02"] = shared.AccessClassStep
	if len(e.LevelAccess) != 1 || e.LevelAccess["01"] != shared.AccessClassFloor {
		t.Fatalf("the event followed the caller's map: %v", e.LevelAccess)
	}
}

func TestAisleAccessProfileDeclaredClearedHasNeitherField(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	for _, levels := range []map[string]shared.AccessClass{nil, {}} {
		e := shared.NewAisleAccessProfileDeclared(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", "", levels)
		if e.AccessClass != "" || e.LevelAccess != nil {
			t.Fatalf("cleared event carries %q / %#v, want no class and a nil level map", e.AccessClass, e.LevelAccess)
		}
	}
}

func TestAisleAccessProfileDeclaredCopyProp(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	rapid.Check(t, func(t *rapid.T) {
		in := rapid.MapOfN(rapid.StringMatching(`[A-Z0-9]{1,3}`),
			rapid.SampledFrom([]shared.AccessClass{shared.AccessClassFloor, shared.AccessClassStep, shared.AccessClassLiftLow, shared.AccessClassLiftHigh, shared.AccessClassVNA}), 0, 8).Draw(t, "levels")
		want := make(map[string]shared.AccessClass, len(in))
		for k, v := range in {
			want[k] = v
		}
		e := shared.NewAisleAccessProfileDeclared(at, "A", "Z", "S", "", in)
		in["ZZZZ"] = shared.AccessClassVNA // the caller edits its own map afterwards
		if len(e.LevelAccess) != len(want) {
			t.Fatalf("event holds %d levels, want %d", len(e.LevelAccess), len(want))
		}
		for k, v := range want {
			if e.LevelAccess[k] != v {
				t.Fatalf("level %q = %q, want %q", k, e.LevelAccess[k], v)
			}
		}
	})
}
