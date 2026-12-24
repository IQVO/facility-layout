package usecases_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

var accessClasses = []shared.AccessClass{
	shared.AccessClassFloor, shared.AccessClassStep, shared.AccessClassLiftLow,
	shared.AccessClassLiftHigh, shared.AccessClassVNA,
}

func drawAccessProfile(t *rapid.T) aisle.AccessProfile {
	p := aisle.AccessProfile{}
	if rapid.Bool().Draw(t, "hasDefault") {
		p.Default = rapid.SampledFrom(accessClasses).Draw(t, "default")
	}
	p.Levels = rapid.MapOfN(rapid.SampledFrom([]string{"01", "02", "03", "06", "A"}), rapid.SampledFrom(accessClasses), 0, 5).Draw(t, "levels")
	return p
}

// assertEventCarries fails unless the last announced event is exactly p.
func assertEventCarries(t *rapid.T, r *accessProfileRig, p aisle.AccessProfile) {
	last := r.declarations()[len(r.declarations())-1]
	if last.AccessClass != p.Default || len(last.LevelAccess) != len(p.Levels) {
		t.Fatalf("event %q/%v does not carry the declared %+v", last.AccessClass, last.LevelAccess, p)
	}
	for k, v := range p.Levels {
		if last.LevelAccess[k] != v {
			t.Fatalf("event level %q = %q, want %q", k, last.LevelAccess[k], v)
		}
	}
}

// TestDeclareAisleAccessProfileSequenceProp drives random valid declarations
// against a model: an event and a profile write happen exactly when the
// declared profile differs from the one before, the event carries exactly the
// declared profile, and the stored profile is always the last one declared.
func TestDeclareAisleAccessProfileSequenceProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		r := newAccessProfileRig(t)
		current := aisle.AccessProfile{}
		wantEvents := 0
		for i, steps := 0, rapid.IntRange(1, 12).Draw(rt, "steps"); i < steps; i++ {
			p := drawAccessProfile(rt)
			if _, err := r.declare(p); err != nil {
				rt.Fatalf("valid profile %+v refused: %v", p, err)
			}
			if !p.Equal(current) {
				wantEvents++
				current = p
				assertEventCarries(rt, r, p)
			}
			if got := len(r.declarations()); got != wantEvents || r.repo.profileSaves != wantEvents {
				rt.Fatalf("after %d steps: events = %d, profile saves = %d, want %d", i+1, got, r.repo.profileSaves, wantEvents)
			}
			if !r.stored().Equal(current) {
				rt.Fatalf("stored %+v, want %+v", r.stored(), current)
			}
		}
		if r.repo.saves != 0 {
			rt.Fatalf("a declaration used the general Save %d times", r.repo.saves)
		}
	})
}
