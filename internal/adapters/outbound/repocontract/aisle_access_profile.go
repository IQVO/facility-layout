// Package repocontract holds repository contract tests that every adapter of
// a port must pass, so the in-memory twin and the Postgres repository cannot
// drift apart. Each adapter's own test file calls the suite with a factory.
package repocontract

import (
	"context"
	"fmt"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// AisleFactory builds a fresh, empty AisleRepo for one test and returns the
// id of a zone that aisles may be stored under (an adapter whose storage
// enforces the parent zone seeds it here).
type AisleFactory func(t *testing.T) (repo ports.AisleRepo, zoneID string)

// LegacyAisleWriter stores a on repo exactly as the code that predates the
// access profile did, so the suite can prove such a row reads as the zero
// profile. A store with no schema (the in-memory twin) just saves.
type LegacyAisleWriter func(t *testing.T, repo ports.AisleRepo, a *aisle.Aisle)

var (
	mixedProfile = aisle.AccessProfile{
		Default: shared.AccessClassLiftLow,
		Levels: map[string]shared.AccessClass{
			"01": shared.AccessClassFloor,
			"02": shared.AccessClassStep,
			"06": shared.AccessClassLiftHigh,
		},
	}
	levelsOnlyProfile  = aisle.AccessProfile{Levels: map[string]shared.AccessClass{"06": shared.AccessClassVNA}}
	defaultOnlyProfile = aisle.AccessProfile{Default: shared.AccessClassStep}
)

// AisleAccessProfile runs the access-profile contract (ADR-0054) against the
// repository the factory builds: a profile round-trips through Create, Save,
// FindByID and ListByZone; an empty profile clears; a nil and an empty level
// map are the same; a row written before the profile existed reads as the
// zero profile; the other aisle fields survive; stored state is isolated from
// the caller's aggregate. The profile has its own write path
// (SaveAccessProfile): an ordinary Save of an existing aisle never writes it,
// and SaveAccessProfile writes nothing else (ADR-0054 decision 10).
func AisleAccessProfile(t *testing.T, newRepo AisleFactory, legacy LegacyAisleWriter) {
	t.Helper()
	for _, c := range []struct {
		name string
		run  func(t *testing.T, newRepo AisleFactory)
	}{
		{"round trip through Save, FindByID and ListByZone", caseRoundTrip},
		{"Create stores the profile", caseCreate},
		{"an aisle never declared reads as the zero profile", caseNeverDeclared},
		{"a row written before the profile existed reads as the zero profile", func(t *testing.T, newRepo AisleFactory) {
			caseLegacyRow(t, newRepo, legacy)
		}},
		{"an empty profile clears what was stored", caseEmptyClears},
		{"a nil and an empty level map are the same profile", caseNilEqualsEmptyMap},
		{"replacing a profile replaces it whole", caseReplaceWhole},
		{"the largest profile round-trips", caseLargestProfile},
		{"profiles belong to their own aisle", caseOwnAisleOnly},
		{"saving other changes keeps the profile and the other fields", caseOtherFieldsSurvive},
		{"stored state is isolated from the caller's aggregate", caseIsolation},
		{"Save of an existing aisle never writes the profile", caseSaveLeavesProfileAlone},
		{"a stale geometry Save after a declaration keeps the profile", caseGeometryAfterDeclare},
		{"a declaration after a geometry update keeps the geometry", caseDeclareAfterGeometry},
		{"SaveAccessProfile on a missing aisle is not found", caseProfileOfMissingAisle},
		{"Save of a new aisle inserts its profile", caseInsertWritesProfile},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, newRepo) })
	}
}

func caseRoundTrip(t *testing.T, newRepo AisleFactory) {
	for name, p := range map[string]aisle.AccessProfile{
		"default and levels": mixedProfile, "levels only": levelsOnlyProfile, "default only": defaultOnlyProfile,
	} {
		t.Run(name, func(t *testing.T) {
			repo, zoneID := newRepo(t)
			a := newAisle(t, zoneID, "A01")
			declare(t, a, p)
			mustSave(t, repo, a)
			assertProfile(t, mustFind(t, repo, a.ID()), p)
			assertProfile(t, mustListOne(t, repo, zoneID), p)
		})
	}
}

func caseCreate(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	if err := repo.Create(context.Background(), a); err != nil {
		t.Fatalf("Create: %v", err)
	}
	assertProfile(t, mustFind(t, repo, a.ID()), mixedProfile)
}

func caseNeverDeclared(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	mustSave(t, repo, a)
	assertProfile(t, mustFind(t, repo, a.ID()), aisle.AccessProfile{})
}

func caseLegacyRow(t *testing.T, newRepo AisleFactory, legacy LegacyAisleWriter) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	legacy(t, repo, a)
	assertProfile(t, mustFind(t, repo, a.ID()), aisle.AccessProfile{})
	assertProfile(t, mustListOne(t, repo, zoneID), aisle.AccessProfile{})
}

func caseEmptyClears(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	mustSave(t, repo, a)
	loaded := mustFind(t, repo, a.ID())
	declare(t, loaded, aisle.AccessProfile{})
	mustSaveProfile(t, repo, loaded)
	assertProfile(t, mustFind(t, repo, a.ID()), aisle.AccessProfile{})
	assertProfile(t, mustListOne(t, repo, zoneID), aisle.AccessProfile{})
}

func caseNilEqualsEmptyMap(t *testing.T, newRepo AisleFactory) {
	for name, levels := range map[string]map[string]shared.AccessClass{
		"nil": nil, "empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			repo, zoneID := newRepo(t)
			a := newAisle(t, zoneID, "A01")
			a.WithPersistedAccessProfile(aisle.AccessProfile{Default: shared.AccessClassStep, Levels: levels})
			mustSave(t, repo, a)
			assertProfile(t, mustFind(t, repo, a.ID()), defaultOnlyProfile)
			a.WithPersistedAccessProfile(aisle.AccessProfile{Levels: levels})
			mustSaveProfile(t, repo, a)
			assertProfile(t, mustFind(t, repo, a.ID()), aisle.AccessProfile{})
		})
	}
}

func caseReplaceWhole(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	mustSave(t, repo, a)
	loaded := mustFind(t, repo, a.ID())
	declare(t, loaded, levelsOnlyProfile)
	mustSaveProfile(t, repo, loaded)
	assertProfile(t, mustFind(t, repo, a.ID()), levelsOnlyProfile)
}

func caseLargestProfile(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	full := aisle.AccessProfile{Default: shared.AccessClassFloor, Levels: map[string]shared.AccessClass{}}
	for i := 0; i < aisle.MaxLevelAccessEntries; i++ {
		full.Levels[fmt.Sprintf("L%02d", i)] = shared.AccessClassVNA
	}
	declare(t, a, full)
	mustSave(t, repo, a)
	assertProfile(t, mustFind(t, repo, a.ID()), full)
}

func caseOwnAisleOnly(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a, b := newAisle(t, zoneID, "A01"), newAisle(t, zoneID, "A02")
	declare(t, a, mixedProfile)
	mustSave(t, repo, a)
	mustSave(t, repo, b)
	assertProfile(t, mustFind(t, repo, a.ID()), mixedProfile)
	assertProfile(t, mustFind(t, repo, b.ID()), aisle.AccessProfile{})
}

func caseOtherFieldsSurvive(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	mustSave(t, repo, a)
	loaded := mustFind(t, repo, a.ID())
	if err := loaded.Decommission(); err != nil {
		t.Fatal(err)
	}
	mustSave(t, repo, loaded)
	got := mustFind(t, repo, a.ID())
	assertProfile(t, got, mixedProfile)
	if got.Status() != shared.Decommissioned || got.SequenceHint() != 1 || got.Direction() != shared.TwoWay {
		t.Fatalf("other fields changed: status=%s hint=%d direction=%s", got.Status(), got.SequenceHint(), got.Direction())
	}
}

func caseIsolation(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	mustSave(t, repo, a)
	// Declaring on a loaded aggregate without saving must not leak.
	loaded := mustFind(t, repo, a.ID())
	declare(t, loaded, aisle.AccessProfile{})
	assertProfile(t, mustFind(t, repo, a.ID()), mixedProfile)
	// Nor may the profile the caller used to declare, mutated afterwards.
	mine := aisle.AccessProfile{Default: shared.AccessClassStep, Levels: map[string]shared.AccessClass{"01": shared.AccessClassFloor}}
	b := newAisle(t, zoneID, "A02")
	declare(t, b, mine)
	mustSave(t, repo, b)
	mine.Levels["01"] = shared.AccessClassVNA
	assertProfile(t, mustFind(t, repo, b.ID()),
		aisle.AccessProfile{Default: shared.AccessClassStep, Levels: map[string]shared.AccessClass{"01": shared.AccessClassFloor}})
}

func newAisle(t *testing.T, zoneID, code string) *aisle.Aisle {
	t.Helper()
	a, err := aisle.NewAisle(zoneID, code, 1, shared.TwoWay)
	if err != nil {
		t.Fatalf("NewAisle: %v", err)
	}
	return a
}

func declare(t *testing.T, a *aisle.Aisle, p aisle.AccessProfile) {
	t.Helper()
	if _, err := a.DeclareAccessProfile(p); err != nil {
		t.Fatalf("DeclareAccessProfile: %v", err)
	}
}

func mustSave(t *testing.T, repo ports.AisleRepo, a *aisle.Aisle) {
	t.Helper()
	if err := repo.Save(context.Background(), a); err != nil {
		t.Fatalf("Save: %v", err)
	}
}

func mustFind(t *testing.T, repo ports.AisleRepo, id string) *aisle.Aisle {
	t.Helper()
	a, err := repo.FindByID(context.Background(), id)
	if err != nil || a == nil {
		t.Fatalf("FindByID(%s) = %v, %v", id, a, err)
	}
	return a
}

func mustListOne(t *testing.T, repo ports.AisleRepo, zoneID string) *aisle.Aisle {
	t.Helper()
	list, err := repo.ListByZone(context.Background(), zoneID)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListByZone(%s) = %d aisles, %v; want 1", zoneID, len(list), err)
	}
	return list[0]
}

func assertProfile(t *testing.T, a *aisle.Aisle, want aisle.AccessProfile) {
	t.Helper()
	if got := a.AccessProfile(); !got.Equal(want) {
		t.Fatalf("access profile = %+v, want %+v", got, want)
	}
}
