package shared_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

func TestParseTrafficMode(t *testing.T) {
	tests := []struct {
		raw     string
		want    shared.TrafficMode
		wantErr error
	}{
		{"PEDESTRIAN", shared.TrafficModePedestrian, nil},
		{"ROBOT_ONLY", shared.TrafficModeRobotOnly, nil},
		{"SHARED", shared.TrafficModeShared, nil},
		{"", "", shared.ErrUnknownTrafficMode},
		{"pedestrian", "", shared.ErrUnknownTrafficMode},
		{"Robot_Only", "", shared.ErrUnknownTrafficMode},
		{"ROBOT-ONLY", "", shared.ErrUnknownTrafficMode},
		{"MIXED", "", shared.ErrUnknownTrafficMode},
		{" SHARED", "", shared.ErrUnknownTrafficMode},
	}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := shared.ParseTrafficMode(tc.raw)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The traffic-mode constant set is the stored and the wire vocabulary
// (migration 0015's CHECK, the event payload): pin every literal.
func TestTrafficModeConstants(t *testing.T) {
	tests := []struct {
		mode shared.TrafficMode
		want string
	}{
		{shared.TrafficModePedestrian, "PEDESTRIAN"},
		{shared.TrafficModeRobotOnly, "ROBOT_ONLY"},
		{shared.TrafficModeShared, "SHARED"},
	}
	for _, tc := range tests {
		if string(tc.mode) != tc.want {
			t.Errorf("constant %q, want %q", string(tc.mode), tc.want)
		}
	}
}

func TestZoneTrafficModeDeclaredCarriesZoneModesAndInstant(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	e := shared.NewZoneTrafficModeDeclared(at, "WH1-STOR-AMB", "WH1", shared.TrafficModeRobotOnly, shared.TrafficModePedestrian)
	if e.EventName() != "ZoneTrafficModeDeclared" ||
		e.EventType() != "com.warehouse.wms.facility-layout.zone.ZoneTrafficModeDeclared" {
		t.Fatalf("name/type = %q / %q", e.EventName(), e.EventType())
	}
	if e.ZoneID != "WH1-STOR-AMB" || e.SiteCode != "WH1" {
		t.Fatalf("event = %+v", e)
	}
	if e.TrafficMode != shared.TrafficModeRobotOnly || e.PreviousTrafficMode != shared.TrafficModePedestrian {
		t.Fatalf("traffic mode / previous = %q / %q", e.TrafficMode, e.PreviousTrafficMode)
	}
	if !e.DeclaredAt.Equal(at) || !e.OccurredAt().Equal(at) {
		t.Fatalf("declaredAt=%v occurredAt=%v want %v", e.DeclaredAt, e.OccurredAt(), at)
	}
}
