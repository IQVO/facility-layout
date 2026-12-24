package shared_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

func TestParseAccessClass(t *testing.T) {
	tests := []struct {
		raw     string
		want    shared.AccessClass
		wantErr error
	}{
		{"FLOOR", shared.AccessClassFloor, nil},
		{"STEP", shared.AccessClassStep, nil},
		{"LIFT_LOW", shared.AccessClassLiftLow, nil},
		{"LIFT_HIGH", shared.AccessClassLiftHigh, nil},
		{"VNA", shared.AccessClassVNA, nil},
		{"", "", shared.ErrUnknownAccessClass},
		{"floor", "", shared.ErrUnknownAccessClass},
		{"Lift_Low", "", shared.ErrUnknownAccessClass},
		{"LIFT-LOW", "", shared.ErrUnknownAccessClass},
		{"LIFT", "", shared.ErrUnknownAccessClass},
		{" VNA", "", shared.ErrUnknownAccessClass},
		{"VNA ", "", shared.ErrUnknownAccessClass},
		{"LIFT_MEDIUM", "", shared.ErrUnknownAccessClass},
	}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := shared.ParseAccessClass(tc.raw)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The five literals are the stored and the wire vocabulary (a CHECK
// constraint and the event payload): pin every one.
func TestAccessClassConstants(t *testing.T) {
	tests := []struct {
		class shared.AccessClass
		want  string
	}{
		{shared.AccessClassFloor, "FLOOR"},
		{shared.AccessClassStep, "STEP"},
		{shared.AccessClassLiftLow, "LIFT_LOW"},
		{shared.AccessClassLiftHigh, "LIFT_HIGH"},
		{shared.AccessClassVNA, "VNA"},
	}
	for _, tc := range tests {
		if string(tc.class) != tc.want {
			t.Fatalf("constant = %q, want %q", tc.class, tc.want)
		}
	}
}

// TestParseAccessClassProp: ParseAccessClass accepts exactly the five
// literals, returns them unchanged, and refuses everything else.
func TestParseAccessClassProp(t *testing.T) {
	known := map[string]bool{"FLOOR": true, "STEP": true, "LIFT_LOW": true, "LIFT_HIGH": true, "VNA": true}
	literals := []string{"FLOOR", "STEP", "LIFT_LOW", "LIFT_HIGH", "VNA"}
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.OneOf(rapid.SampledFrom(literals), rapid.String()).Draw(t, "raw")
		got, err := shared.ParseAccessClass(raw)
		if known[raw] {
			if err != nil || string(got) != raw {
				t.Fatalf("ParseAccessClass(%q) = %q, %v", raw, got, err)
			}
			return
		}
		if !errors.Is(err, shared.ErrUnknownAccessClass) || got != "" {
			t.Fatalf("ParseAccessClass(%q) = %q, %v; want ErrUnknownAccessClass", raw, got, err)
		}
	})
}
