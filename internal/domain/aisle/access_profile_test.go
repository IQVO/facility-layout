package aisle_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// fataler is what testing.T and rapid.T share.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func newTestAisle(t fataler) *aisle.Aisle {
	t.Helper()
	a, err := aisle.NewAisle("WH1-STOR-AMB", "A07", 7, shared.TwoWay)
	if err != nil {
		t.Fatalf("NewAisle: %v", err)
	}
	return a
}

func levels(kv ...string) map[string]shared.AccessClass {
	m := map[string]shared.AccessClass{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = shared.AccessClass(kv[i+1])
	}
	return m
}

func manyLevels(n int) map[string]shared.AccessClass {
	m := map[string]shared.AccessClass{}
	for i := 0; i < n; i++ {
		m[fmt.Sprintf("L%02d", i)] = shared.AccessClassStep
	}
	return m
}

func TestNewAisleHasNoAccessProfile(t *testing.T) {
	p := newTestAisle(t).AccessProfile()
	if !p.IsEmpty() || p.Default != "" || len(p.Levels) != 0 {
		t.Fatalf("a new aisle has profile %+v, want none", p)
	}
}

func TestDeclareAccessProfile(t *testing.T) {
	full := aisle.AccessProfile{
		Default: shared.AccessClassLiftLow,
		Levels:  levels("01", "FLOOR", "02", "STEP", "06", "LIFT_HIGH"),
	}
	tests := []struct {
		name string
		in   aisle.AccessProfile
		want aisle.AccessProfile
	}{
		{"default only", aisle.AccessProfile{Default: shared.AccessClassVNA}, aisle.AccessProfile{Default: shared.AccessClassVNA}},
		{"levels only", aisle.AccessProfile{Levels: levels("06", "LIFT_HIGH")}, aisle.AccessProfile{Levels: levels("06", "LIFT_HIGH")}},
		{"default plus levels", full, full},
		{"alphanumeric level key", aisle.AccessProfile{Levels: levels("A1", "STEP")}, aisle.AccessProfile{Levels: levels("A1", "STEP")}},
		{"empty levels map is no levels", aisle.AccessProfile{Default: shared.AccessClassStep, Levels: map[string]shared.AccessClass{}}, aisle.AccessProfile{Default: shared.AccessClassStep}},
		{"exactly 64 levels", aisle.AccessProfile{Levels: manyLevels(64)}, aisle.AccessProfile{Levels: manyLevels(64)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestAisle(t)
			changed, err := a.DeclareAccessProfile(tc.in)
			if err != nil || !changed {
				t.Fatalf("DeclareAccessProfile = %v, %v; want changed", changed, err)
			}
			got := a.AccessProfile()
			if got.Default != tc.want.Default || !reflect.DeepEqual(got.Levels, tc.want.Levels) && len(got.Levels)+len(tc.want.Levels) > 0 {
				t.Fatalf("profile = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDeclareAccessProfileRefusals(t *testing.T) {
	tests := []struct {
		name    string
		in      aisle.AccessProfile
		wantErr error
	}{
		{"unknown default", aisle.AccessProfile{Default: "LIFT_MEDIUM"}, shared.ErrUnknownAccessClass},
		{"lowercase default", aisle.AccessProfile{Default: "floor"}, shared.ErrUnknownAccessClass},
		{"unknown level value", aisle.AccessProfile{Levels: levels("01", "TALL")}, shared.ErrUnknownAccessClass},
		{"empty level value", aisle.AccessProfile{Levels: levels("01", "")}, shared.ErrUnknownAccessClass},
		{"empty level key", aisle.AccessProfile{Levels: levels("", "STEP")}, aisle.ErrInvalidLevelAccess},
		{"lowercase level key", aisle.AccessProfile{Levels: levels("a1", "STEP")}, aisle.ErrInvalidLevelAccess},
		{"level key with hyphen", aisle.AccessProfile{Levels: levels("0-1", "STEP")}, aisle.ErrInvalidLevelAccess},
		{"level key with space", aisle.AccessProfile{Levels: levels(" 01", "STEP")}, aisle.ErrInvalidLevelAccess},
		{"65 levels", aisle.AccessProfile{Levels: manyLevels(65)}, aisle.ErrInvalidLevelAccess},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestAisle(t)
			if _, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: shared.AccessClassStep}); err != nil {
				t.Fatalf("seed: %v", err)
			}
			changed, err := a.DeclareAccessProfile(tc.in)
			if !errors.Is(err, tc.wantErr) || changed {
				t.Fatalf("DeclareAccessProfile = %v, %v; want %v", changed, err, tc.wantErr)
			}
			if got := a.AccessProfile(); got.Default != shared.AccessClassStep || len(got.Levels) != 0 {
				t.Fatalf("a refused declaration changed the profile to %+v", got)
			}
		})
	}
}

func TestDeclareAccessProfileDecommissionedRefusesFirst(t *testing.T) {
	a := newTestAisle(t)
	if err := a.Decommission(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []aisle.AccessProfile{
		{Default: shared.AccessClassVNA},
		{Default: "NOPE"}, // invalid too: the retirement is reported first
		{},
	} {
		changed, err := a.DeclareAccessProfile(p)
		if !errors.Is(err, aisle.ErrAisleDecommissioned) || changed {
			t.Fatalf("DeclareAccessProfile(%+v) = %v, %v; want ErrAisleDecommissioned", p, changed, err)
		}
	}
	if !a.AccessProfile().IsEmpty() {
		t.Fatalf("a retired aisle gained a profile")
	}
}

func TestDeclareAccessProfileSameProfileIsNoOp(t *testing.T) {
	a := newTestAisle(t)
	p := aisle.AccessProfile{Default: shared.AccessClassLiftLow, Levels: levels("01", "FLOOR")}
	if changed, err := a.DeclareAccessProfile(p); err != nil || !changed {
		t.Fatalf("first = %v, %v", changed, err)
	}
	// An equal profile built from a different map, and nil vs empty maps, are the same profile.
	same := aisle.AccessProfile{Default: shared.AccessClassLiftLow, Levels: levels("01", "FLOOR")}
	if changed, err := a.DeclareAccessProfile(same); err != nil || changed {
		t.Fatalf("same profile = %v, %v; want no change", changed, err)
	}
	if changed, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: shared.AccessClassLiftLow, Levels: levels("01", "STEP")}); err != nil || !changed {
		t.Fatalf("a changed level value = %v, %v; want changed", changed, err)
	}
	if changed, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: shared.AccessClassStep, Levels: levels("01", "STEP")}); err != nil || !changed {
		t.Fatalf("a changed default = %v, %v; want changed", changed, err)
	}
	if changed, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: shared.AccessClassStep, Levels: levels("02", "STEP")}); err != nil || !changed {
		t.Fatalf("a changed level key = %v, %v; want changed", changed, err)
	}
}

func TestDeclareAccessProfileEmptyClears(t *testing.T) {
	a := newTestAisle(t)
	// Clearing an aisle that has no profile is a no-op, nil or empty alike.
	for _, empty := range []aisle.AccessProfile{{}, {Levels: map[string]shared.AccessClass{}}} {
		if changed, err := a.DeclareAccessProfile(empty); err != nil || changed {
			t.Fatalf("clear of an empty profile = %v, %v; want no change", changed, err)
		}
	}
	if _, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: shared.AccessClassVNA, Levels: levels("01", "FLOOR")}); err != nil {
		t.Fatal(err)
	}
	changed, err := a.DeclareAccessProfile(aisle.AccessProfile{})
	if err != nil || !changed {
		t.Fatalf("clear = %v, %v; want changed", changed, err)
	}
	if !a.AccessProfile().IsEmpty() {
		t.Fatalf("profile after clear = %+v", a.AccessProfile())
	}
	// Clearing again is a no-op.
	if changed, err := a.DeclareAccessProfile(aisle.AccessProfile{}); err != nil || changed {
		t.Fatalf("second clear = %v, %v", changed, err)
	}
}

// The aisle owns its profile: a caller mutating the map it passed in, or
// the map a read returned, does not reach the aisle.
func TestAccessProfileIsCopiedInAndOut(t *testing.T) {
	a := newTestAisle(t)
	in := levels("01", "FLOOR")
	if _, err := a.DeclareAccessProfile(aisle.AccessProfile{Levels: in}); err != nil {
		t.Fatal(err)
	}
	in["01"] = shared.AccessClassVNA
	in["02"] = shared.AccessClassStep
	out := a.AccessProfile()
	if !reflect.DeepEqual(out.Levels, levels("01", "FLOOR")) {
		t.Fatalf("aisle follows the caller's map: %+v", out.Levels)
	}
	out.Levels["01"] = shared.AccessClassVNA
	delete(out.Levels, "02")
	if got := a.AccessProfile().Levels; !reflect.DeepEqual(got, levels("01", "FLOOR")) {
		t.Fatalf("aisle follows a read's map: %+v", got)
	}
}

func TestWithPersistedAccessProfile(t *testing.T) {
	p := aisle.AccessProfile{Default: shared.AccessClassVNA, Levels: levels("03", "STEP")}
	a := aisle.RehydrateAisle("WH1-STOR-AMB", "A07", 7, shared.TwoWay, shared.Active, shared.Segment{})
	if got := a.WithPersistedAccessProfile(p); got != a {
		t.Fatal("WithPersistedAccessProfile must return the same aisle")
	}
	got := a.AccessProfile()
	if got.Default != p.Default || !reflect.DeepEqual(got.Levels, p.Levels) {
		t.Fatalf("profile = %+v, want %+v", got, p)
	}
	p.Levels["03"] = shared.AccessClassVNA
	if a.AccessProfile().Levels["03"] != shared.AccessClassStep {
		t.Fatal("persisted profile aliases the caller's map")
	}
	// A rehydrated aisle with no profile reads none; a decommissioned one keeps what it had.
	if !aisle.RehydrateAisle("WH1-STOR-AMB", "A08", 1, shared.OneWay, shared.Decommissioned, shared.Segment{}).AccessProfile().IsEmpty() {
		t.Fatal("rehydrated aisle without a stored profile must read none")
	}
}

func TestAccessProfileResolve(t *testing.T) {
	p := aisle.AccessProfile{Default: shared.AccessClassLiftLow, Levels: levels("01", "FLOOR", "06", "LIFT_HIGH")}
	tests := []struct {
		profile aisle.AccessProfile
		level   string
		want    shared.AccessClass
		wantOK  bool
	}{
		{p, "06", shared.AccessClassLiftHigh, true},
		{p, "01", shared.AccessClassFloor, true}, // FLOOR is a real answer: the aisle default does not leak through
		{p, "03", shared.AccessClassLiftLow, true},
		{p, "6", shared.AccessClassLiftLow, true}, // exact text: "6" is not "06"
		{aisle.AccessProfile{Levels: levels("06", "LIFT_HIGH")}, "03", "", false},
		{aisle.AccessProfile{Levels: levels("06", "LIFT_HIGH")}, "06", shared.AccessClassLiftHigh, true},
		{aisle.AccessProfile{}, "01", "", false},
		{aisle.AccessProfile{Default: shared.AccessClassVNA}, "01", shared.AccessClassVNA, true},
	}
	for _, tc := range tests {
		got, ok := tc.profile.Resolve(tc.level)
		if got != tc.want || ok != tc.wantOK {
			t.Fatalf("Resolve(%q) on %+v = %q, %v; want %q, %v", tc.level, tc.profile, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestAccessProfileIsEmpty(t *testing.T) {
	if !(aisle.AccessProfile{}).IsEmpty() || !(aisle.AccessProfile{Levels: map[string]shared.AccessClass{}}).IsEmpty() {
		t.Fatal("zero and empty-map profiles are empty")
	}
	if (aisle.AccessProfile{Default: shared.AccessClassStep}).IsEmpty() || (aisle.AccessProfile{Levels: levels("01", "STEP")}).IsEmpty() {
		t.Fatal("a profile with a default or a level is not empty")
	}
}
