package aisle_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

var accessClassLiterals = []string{"FLOOR", "STEP", "LIFT_LOW", "LIFT_HIGH", "VNA"}

// genClass draws a class: usually a real one, sometimes a near miss.
func genClass(label string) *rapid.Generator[shared.AccessClass] {
	return rapid.Custom(func(t *rapid.T) shared.AccessClass {
		return shared.AccessClass(rapid.OneOf(
			rapid.SampledFrom(accessClassLiterals), rapid.SampledFrom(accessClassLiterals), rapid.SampledFrom(accessClassLiterals),
			rapid.SampledFrom([]string{"", "floor", "LIFT", "LIFT_MEDIUM", " VNA"}),
		).Draw(t, label))
	})
}

// genLevelKey draws a level key: mostly [A-Z0-9]+, sometimes a refused shape.
func genLevelKey() *rapid.Generator[string] {
	good := rapid.StringMatching(`[A-Z0-9]{1,3}`)
	bad := rapid.SampledFrom([]string{"", "a1", "0-1", " 01", "01 ", "@", "[", "/", ":", "é"})
	return rapid.OneOf(good, good, good, bad)
}

func genLevels(maxN int) *rapid.Generator[map[string]shared.AccessClass] {
	return rapid.Custom(func(t *rapid.T) map[string]shared.AccessClass {
		n := rapid.IntRange(0, maxN).Draw(t, "n")
		m := map[string]shared.AccessClass{}
		for i := 0; i < n; i++ {
			m[genLevelKey().Draw(t, "key")] = genClass("value").Draw(t, "value")
		}
		return m
	})
}

func isKeyOK(k string) bool {
	return k != "" && strings.Trim(k, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == ""
}

func isClassOK(c shared.AccessClass) bool {
	for _, l := range accessClassLiterals {
		if string(c) == l {
			return true
		}
	}
	return false
}

// modelErr is the specification of AccessProfile.Validate, written
// independently of it: the default is checked first, then the number of
// entries, then each entry (key before value); a map is walked in sorted
// order so the answer does not depend on iteration order.
func modelAccessErr(def shared.AccessClass, lv map[string]shared.AccessClass) error {
	if def != "" && !isClassOK(def) {
		return shared.ErrUnknownAccessClass
	}
	if len(lv) > 64 {
		return aisle.ErrInvalidLevelAccess
	}
	var keyBad, valueBad bool
	for k, v := range lv {
		if !isKeyOK(k) {
			keyBad = true
		}
		if !isClassOK(v) {
			valueBad = true
		}
	}
	switch {
	case keyBad:
		return aisle.ErrInvalidLevelAccess
	case valueBad:
		return shared.ErrUnknownAccessClass
	}
	return nil
}

// TestAccessProfileValidationProp: Declare accepts exactly the profiles
// whose default is a class or empty, whose keys are [A-Z0-9]+, whose values
// are classes and which have at most 64 entries; a refusal names the right
// sentinel and leaves the aisle as it was; an acceptance stores an equal
// profile (an empty map is no map).
func TestAccessProfileValidationProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		def := genClass("default").Draw(t, "default")
		lv := genLevels(5).Draw(t, "levels")
		a := newTestAisle(t)
		seed := aisle.AccessProfile{Default: shared.AccessClassStep, Levels: levels("09", "VNA")}
		if _, err := a.DeclareAccessProfile(seed); err != nil {
			t.Fatalf("seed: %v", err)
		}
		changed, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: def, Levels: lv})
		want := modelAccessErr(def, lv)
		if want != nil {
			if !errors.Is(err, want) || changed {
				t.Fatalf("Declare(%q, %v) = %v, %v; want %v", def, lv, changed, err, want)
			}
			if got := a.AccessProfile(); got.Default != seed.Default || !reflect.DeepEqual(got.Levels, seed.Levels) {
				t.Fatalf("a refusal changed the profile to %+v", got)
			}
			return
		}
		checkAccepted(t, a, seed, aisle.AccessProfile{Default: def, Levels: lv}, changed, err)
	})
}

// TestAccessProfileSizeBoundaryProp: 64 entries are accepted, 65 refused,
// whatever the keys are.
func TestAccessProfileSizeBoundaryProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.SampledFrom([]int{0, 1, 63, 64, 65, 66, 100}).Draw(t, "n")
		class := shared.AccessClass(rapid.SampledFrom(accessClassLiterals).Draw(t, "class"))
		m := manyLevels(n)
		for k := range m {
			m[k] = class
		}
		_, err := newTestAisle(t).DeclareAccessProfile(aisle.AccessProfile{Levels: m})
		if n > 64 {
			if !errors.Is(err, aisle.ErrInvalidLevelAccess) {
				t.Fatalf("%d levels: %v, want ErrInvalidLevelAccess", n, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("%d levels: %v", n, err)
		}
	})
}

// TestAccessProfileResolveProp: Resolve is `levels[level] ?? default ?? none`
// for every profile the aisle accepts and every level text, and an
// absent answer is the empty class.
func TestAccessProfileResolveProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		def := shared.AccessClass(rapid.SampledFrom(append([]string{""}, accessClassLiterals...)).Draw(t, "default"))
		lv := map[string]shared.AccessClass{}
		for i, n := 0, rapid.IntRange(0, 4).Draw(t, "n"); i < n; i++ {
			lv[rapid.SampledFrom([]string{"01", "02", "06", "A1", "1"}).Draw(t, "key")] = shared.AccessClass(rapid.SampledFrom(accessClassLiterals).Draw(t, "value"))
		}
		a := newTestAisle(t)
		if _, err := a.DeclareAccessProfile(aisle.AccessProfile{Default: def, Levels: lv}); err != nil {
			t.Fatalf("Declare: %v", err)
		}
		level := rapid.SampledFrom([]string{"01", "02", "03", "06", "A1", "1", "", "01 "}).Draw(t, "level")
		got, ok := a.AccessProfile().Resolve(level)
		var want shared.AccessClass
		switch v, found := lv[level]; {
		case found:
			want = v
		default:
			want = def
		}
		if got != want || ok != (want != "") {
			t.Fatalf("Resolve(%q) on default %q levels %v = %q, %v; want %q", level, def, lv, got, ok, want)
		}
	})
}

// TestAccessProfileIdempotenceProp: declaring a profile twice reports a
// change at most once, whatever came before, and a clear always ends empty.
func TestAccessProfileIdempotenceProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a := newTestAisle(t)
		for i, n := 0, rapid.IntRange(0, 4).Draw(t, "steps"); i < n; i++ {
			p := aisle.AccessProfile{Default: shared.AccessClass(rapid.SampledFrom(append([]string{""}, accessClassLiterals...)).Draw(t, "d")),
				Levels: levels("01", rapid.SampledFrom(accessClassLiterals).Draw(t, "v"))}
			if rapid.Bool().Draw(t, "clear") {
				p = aisle.AccessProfile{}
			}
			if _, err := a.DeclareAccessProfile(p); err != nil {
				t.Fatalf("Declare(%+v): %v", p, err)
			}
			if changed, err := a.DeclareAccessProfile(p); err != nil || changed {
				t.Fatalf("the same profile twice: changed %v, err %v", changed, err)
			}
			if p.IsEmpty() != a.AccessProfile().IsEmpty() {
				t.Fatalf("declared %+v, aisle holds %+v", p, a.AccessProfile())
			}
		}
	})
}

// checkAccepted asserts what an accepted declaration did: no error, changed
// iff the profile differs from the previous one, and the stored profile
// equals the declared one (an empty map is no map).
func checkAccepted(t *rapid.T, a *aisle.Aisle, previous, declared aisle.AccessProfile, changed bool, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("Declare(%+v): %v", declared, err)
	}
	if same := previous.Equal(declared); changed == same {
		t.Fatalf("changed = %v, but the profile equals the previous one: %v", changed, same)
	}
	wantLevels := declared.Levels
	if len(wantLevels) == 0 {
		wantLevels = nil
	}
	got := a.AccessProfile()
	if got.Default != declared.Default || !reflect.DeepEqual(got.Levels, wantLevels) {
		t.Fatalf("stored %+v, declared %+v", got, declared)
	}
}
