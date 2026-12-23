//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/repocontract"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

const profileZoneID = "WH1-STOR-AMB"

// seedProfileZone creates site WH1 and zone WH1-STOR-AMB, the parents the
// aisles table's foreign key requires.
func seedProfileZone(t *testing.T, ctx context.Context, pool *pgxPool) {
	t.Helper()
	s, err := site.NewSite("WH1", "Fulfilment Centre One")
	if err != nil {
		t.Fatalf("site: %v", err)
	}
	if err := postgres.NewSiteRepo(pool).Save(ctx, s); err != nil {
		t.Fatalf("save site: %v", err)
	}
	z, err := zone.NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
	if err != nil {
		t.Fatalf("zone: %v", err)
	}
	if err := postgres.NewZoneRepo(pool).Create(ctx, z); err != nil {
		t.Fatalf("create zone: %v", err)
	}
}

// insertPre0018Aisle writes an aisle with the INSERT the code ran before the
// access profile columns existed.
func insertPre0018Aisle(t *testing.T, ctx context.Context, pool *pgxPool, a *aisle.Aisle) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
		INSERT INTO aisles (id, zone_id, aisle_code, sequence_hint, direction, status)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, a.ID(), a.ZoneID(), a.AisleCode(), a.SequenceHint(), string(a.Direction()), string(a.Status())); err != nil {
		t.Fatalf("insert a pre-profile aisle: %v", err)
	}
}

// TestPostgresAisleRepoAccessProfileContract holds the Postgres repository to
// the contract the in-memory twin also passes (ADR-0054).
func TestPostgresAisleRepoAccessProfileContract(t *testing.T) {
	repocontract.AisleAccessProfile(t,
		func(t *testing.T) (ports.AisleRepo, string) {
			ctx, pool := newPool(t)
			seedProfileZone(t, ctx, pool)
			return postgres.NewAisleRepo(pool), profileZoneID
		},
		func(t *testing.T, repo ports.AisleRepo, a *aisle.Aisle) {
			t.Helper()
			// The repo under test was built over the pool newPool opened; open
			// a second handle on the same database for the raw legacy INSERT.
			ctx := context.Background()
			pool, err := postgres.NewPool(ctx, sharedDatabaseURL(t))
			if err != nil {
				t.Fatalf("open pool: %v", err)
			}
			t.Cleanup(pool.Close)
			insertPre0018Aisle(t, ctx, pool, a)
		})
}

// TestPostgresAisleAccessProfileStorage proves the stored shape: a cleared or
// never-declared profile is NULL in both columns, a declared one is the class
// text and a JSON object, and the database itself refuses what the domain
// never writes.
func TestPostgresAisleAccessProfileStorage(t *testing.T) {
	ctx, pool := newPool(t)
	seedProfileZone(t, ctx, pool)
	repo := postgres.NewAisleRepo(pool)

	a, err := aisle.NewAisle(profileZoneID, "A01", 1, shared.TwoWay)
	if err != nil {
		t.Fatal(err)
	}
	read := func() (class *string, levels *string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT access_class, level_access::text FROM aisles WHERE id = $1`, a.ID()).Scan(&class, &levels); err != nil {
			t.Fatalf("read columns: %v", err)
		}
		return class, levels
	}

	t.Run("a never-declared aisle stores NULL in both columns", func(t *testing.T) {
		if err := repo.Create(ctx, a); err != nil {
			t.Fatal(err)
		}
		if class, levels := read(); class != nil || levels != nil {
			t.Fatalf("columns = %v / %v, want NULL / NULL", class, levels)
		}
	})
	t.Run("a declared profile stores the class text and a JSON object", func(t *testing.T) {
		if _, err := a.DeclareAccessProfile(aisle.AccessProfile{
			Default: shared.AccessClassLiftLow,
			Levels:  map[string]shared.AccessClass{"06": shared.AccessClassLiftHigh, "01": shared.AccessClassFloor},
		}); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveAccessProfile(ctx, a); err != nil {
			t.Fatal(err)
		}
		class, levels := read()
		if class == nil || *class != "LIFT_LOW" || levels == nil || *levels != `{"01": "FLOOR", "06": "LIFT_HIGH"}` {
			t.Fatalf("columns = %v / %v", deref(class), deref(levels))
		}
	})
	t.Run("clearing stores NULL again, not an empty object", func(t *testing.T) {
		if _, err := a.DeclareAccessProfile(aisle.AccessProfile{Levels: map[string]shared.AccessClass{}}); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveAccessProfile(ctx, a); err != nil {
			t.Fatal(err)
		}
		if class, levels := read(); class != nil || levels != nil {
			t.Fatalf("columns = %v / %v, want NULL / NULL", deref(class), deref(levels))
		}
	})
	t.Run("the CHECK constraints refuse a class outside the vocabulary and a non-object", func(t *testing.T) {
		for name, stmt := range map[string]string{
			"unknown default":       `UPDATE aisles SET access_class = 'FORKLIFT' WHERE id = $1`,
			"lower-case default":    `UPDATE aisles SET access_class = 'floor' WHERE id = $1`,
			"levels as an array":    `UPDATE aisles SET level_access = '["01"]'::jsonb WHERE id = $1`,
			"levels as a string":    `UPDATE aisles SET level_access = '"01"'::jsonb WHERE id = $1`,
			"levels as a JSON null": `UPDATE aisles SET level_access = 'null'::jsonb WHERE id = $1`,
		} {
			if _, err := pool.Exec(ctx, stmt, a.ID()); err == nil {
				t.Errorf("%s: the database accepted it", name)
			}
		}
	})
}

// TestAisleRepo_RefusesACorruptAccessProfileRow pins the repository's promise
// that a stored level key or class outside the domain's rules is a corrupt
// row, not a profile: FindByID and ListByZone return an error (the JSON
// content is the part no CHECK constraint covers).
func TestAisleRepo_RefusesACorruptAccessProfileRow(t *testing.T) {
	ctx, pool := newPool(t)
	seedProfileZone(t, ctx, pool)
	repo := postgres.NewAisleRepo(pool)

	for name, tc := range map[string]struct {
		levels  string
		wantErr error
	}{
		"unknown class value": {`{"01": "FORKLIFT"}`, shared.ErrUnknownAccessClass},
		"bad level key":       {`{"b2": "FLOOR"}`, aisle.ErrInvalidLevelAccess},
		"value not a string":  {`{"01": 3}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, `DELETE FROM aisles`); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `
				INSERT INTO aisles (id, zone_id, aisle_code, sequence_hint, direction, status, level_access)
				VALUES ('WH1-STOR-AMB-A01', $1, 'A01', 1, 'TwoWay', 'Active', $2::jsonb)
			`, profileZoneID, tc.levels); err != nil {
				t.Fatalf("plant corrupt row: %v", err)
			}
			got, err := repo.FindByID(ctx, "WH1-STOR-AMB-A01")
			if err == nil {
				t.Fatalf("FindByID read %+v; the repo must refuse the row", got.AccessProfile())
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("FindByID error = %v, want one wrapping %v", err, tc.wantErr)
			}
			if _, err := repo.ListByZone(ctx, profileZoneID); err == nil {
				t.Fatal("ListByZone must refuse a corrupt access profile row too")
			}
		})
	}
}

func deref(s *string) string {
	if s == nil {
		return "NULL"
	}
	return *s
}
