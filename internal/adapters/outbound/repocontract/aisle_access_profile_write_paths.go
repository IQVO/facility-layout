package repocontract

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// The access profile has its own write path (ADR-0054 decision 10). These
// cases pin the two halves of that: an ordinary Save of an existing aisle
// (geometry, decommission) must not write the profile, and SaveAccessProfile
// must write nothing but the profile, so two writers that loaded the same
// aisle can never undo each other's field.

func caseSaveLeavesProfileAlone(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	mustSave(t, repo, a)
	// The aggregate says something else, but Save is not the profile's path.
	declare(t, a, levelsOnlyProfile)
	mustSave(t, repo, a)
	assertProfile(t, mustFind(t, repo, a.ID()), mixedProfile)
	// ... and the dedicated path does write it.
	mustSaveProfile(t, repo, a)
	assertProfile(t, mustFind(t, repo, a.ID()), levelsOnlyProfile)
}

func caseGeometryAfterDeclare(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	mustSave(t, repo, newAisle(t, zoneID, "A01"))
	stale := mustFind(t, repo, zoneID+"-A01") // loaded before the declaration
	declarer := mustFind(t, repo, zoneID+"-A01")
	declare(t, declarer, mixedProfile)
	mustSaveProfile(t, repo, declarer)
	if err := stale.SetCentreline(centreline(t)); err != nil {
		t.Fatal(err)
	}
	mustSave(t, repo, stale)
	got := mustFind(t, repo, stale.ID())
	assertProfile(t, got, mixedProfile)
	if got.Centreline().IsZero() {
		t.Fatal("the geometry Save was lost")
	}
}

func caseDeclareAfterGeometry(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	mustSave(t, repo, newAisle(t, zoneID, "A01"))
	declarer := mustFind(t, repo, zoneID+"-A01") // loaded before the geometry
	geometry := mustFind(t, repo, zoneID+"-A01")
	if err := geometry.SetCentreline(centreline(t)); err != nil {
		t.Fatal(err)
	}
	mustSave(t, repo, geometry)
	declare(t, declarer, mixedProfile)
	mustSaveProfile(t, repo, declarer)
	got := mustFind(t, repo, declarer.ID())
	assertProfile(t, got, mixedProfile)
	if got.Centreline().IsZero() {
		t.Fatal("the declaration reverted the geometry")
	}
}

func caseProfileOfMissingAisle(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := newAisle(t, zoneID, "A01")
	declare(t, a, mixedProfile)
	if err := repo.SaveAccessProfile(context.Background(), a); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("SaveAccessProfile on a missing aisle = %v, want ports.ErrNotFound", err)
	}
	if found, err := repo.FindByID(context.Background(), a.ID()); err != nil || found != nil {
		t.Fatalf("SaveAccessProfile must not create the aisle: %v, %v", found, err)
	}
}

// caseInsertWritesProfile: the INSERT arm of Save stores whatever profile a
// new (here: rehydrated) aggregate carries.
func caseInsertWritesProfile(t *testing.T, newRepo AisleFactory) {
	repo, zoneID := newRepo(t)
	a := aisle.RehydrateAisle(zoneID, "A07", 7, shared.OneWay, shared.Active, shared.Segment{}).
		WithPersistedAccessProfile(mixedProfile)
	mustSave(t, repo, a)
	got := mustFind(t, repo, a.ID())
	assertProfile(t, got, mixedProfile)
	if got.SequenceHint() != 7 || got.Direction() != shared.OneWay {
		t.Fatalf("other fields lost: hint=%d direction=%s", got.SequenceHint(), got.Direction())
	}
}

func mustSaveProfile(t *testing.T, repo ports.AisleRepo, a *aisle.Aisle) {
	t.Helper()
	if err := repo.SaveAccessProfile(context.Background(), a); err != nil {
		t.Fatalf("SaveAccessProfile: %v", err)
	}
}

func centreline(t *testing.T) shared.Segment {
	t.Helper()
	start, err := shared.NewPoint3D(0, 1.5, 0)
	if err != nil {
		t.Fatal(err)
	}
	end, err := shared.NewPoint3D(20, 1.5, 0)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := shared.NewSegment(start, end)
	if err != nil {
		t.Fatal(err)
	}
	return seg
}
