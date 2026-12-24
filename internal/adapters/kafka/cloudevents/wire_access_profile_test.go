package cloudevents_test

import (
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

var accessProfileAt = time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)

// TestWireData_AisleAccessProfileDeclaredBytes pins the data bytes of the
// three shapes: field order is the wire order, level keys are sorted, and an
// absent default or an empty level map is omitted, never null or {}.
func TestWireData_AisleAccessProfileDeclaredBytes(t *testing.T) {
	const head = `{"eventName":"AisleAccessProfileDeclared","eventType":"com.warehouse.wms.facility-layout.aisle.AisleAccessProfileDeclared","occurredAt":"2026-12-03T09:30:00Z","aisleId":"WH1-STOR-AMB-A07","zoneId":"WH1-STOR-AMB","siteCode":"WH1"`
	const tail = `,"declaredAt":"2026-12-03T09:30:00Z"}`
	cases := []struct {
		name   string
		class  shared.AccessClass
		levels map[string]shared.AccessClass
		want   string
	}{
		{"default and levels", shared.AccessClassLiftLow,
			map[string]shared.AccessClass{"06": shared.AccessClassLiftHigh, "01": shared.AccessClassFloor, "02": shared.AccessClassStep},
			head + `,"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","02":"STEP","06":"LIFT_HIGH"}` + tail},
		{"levels only", "", map[string]shared.AccessClass{"06": shared.AccessClassLiftHigh},
			head + `,"levelAccess":{"06":"LIFT_HIGH"}` + tail},
		{"default only", shared.AccessClassVNA, nil, head + `,"accessClass":"VNA"` + tail},
		{"cleared, nil levels", "", nil, head + tail},
		{"cleared, empty levels", "", map[string]shared.AccessClass{}, head + tail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := shared.NewAisleAccessProfileDeclared(accessProfileAt, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", tc.class, tc.levels)
			_, payload := marshalWire(t, e)
			if string(payload) != tc.want {
				t.Fatalf("payload\n got: %s\nwant: %s", payload, tc.want)
			}
		})
	}
}

// TestWireData_AisleRegisteredCarriesNoAccessProfile is the legacy-unchanged
// check at the data level: the aisle events that exist today did not grow the
// profile fields, so every consumer and golden of them is untouched.
func TestWireData_AisleRegisteredCarriesNoAccessProfile(t *testing.T) {
	e := shared.NewAisleRegistered(accessProfileAt, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "A07", 7, shared.TwoWay)
	decoded, payload := marshalWire(t, e)
	for _, field := range []string{"accessClass", "levelAccess", "declaredAt", "siteCode"} {
		if _, ok := decoded[field]; ok {
			t.Errorf("AisleRegistered gained %q: %s", field, payload)
		}
	}
	if len(decoded) != 8 {
		t.Errorf("AisleRegistered carries %d fields, want the 8 it always had: %s", len(decoded), payload)
	}
}
