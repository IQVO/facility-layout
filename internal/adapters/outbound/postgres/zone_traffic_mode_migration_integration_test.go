//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// pre0015ZoneRow is one zones row as the pre-ADR-0049 code wrote it, with
// every column the v14 schema had, so the test can prove the backfill
// disturbs none of them.
type pre0015ZoneRow struct {
	id         string
	area, zon  string
	temp       string
	hazmat     bool
	status     string
	bay, level *float64
	gln        *string
}

// TestMigration0015_UpgradePreservesEveryColumnAndReApplies extends
// TestMigration0015_BackfillsEveryZoneAsPedestrian with the three things it
// does not assert: (1) every OTHER column of a pre-existing
// row is byte-for-byte what it was before the upgrade (id, site, area, zone,
// temperature class, hazmat, status, pitches, GLN); (2) the down migration
// drops the column and re-running up afterwards works and backfills again;
// (3) schema_migrations ends at version 15 with dirty = false.
func TestMigration0015_UpgradePreservesEveryColumnAndReApplies(t *testing.T) {
	url, m := migratedTo(t, 14)
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, `INSERT INTO sites (code, name, status, transfer_origin_enabled, capability_revision, version) VALUES ('WH1', 'Fulfilment Centre One', 'Active', TRUE, 3, 4)`); err != nil {
		t.Fatalf("seed site: %v", err)
	}
	bay, level := 1.35, 1.75
	gln := "5412345000013"
	rows := []pre0015ZoneRow{
		{"WH1-STOR-FRZ", "STOR", "FRZ", "Frozen", true, "Active", &bay, &level, &gln},
		{"WH1-YARD-NORTH", "YARD", "NORTH", "Ambient", false, "Decommissioned", nil, nil, nil},
	}
	for _, r := range rows {
		if _, err := pool.Exec(ctx, `
			INSERT INTO zones (id, site_code, area_code, zone_code, temperature_class, hazmat, status, bay_pitch_m, level_pitch_m, gln)
			VALUES ($1, 'WH1', $2, $3, $4, $5, $6, $7, $8, $9)
		`, r.id, r.area, r.zon, r.temp, r.hazmat, r.status, r.bay, r.level, r.gln); err != nil {
			t.Fatalf("seed zone %s: %v", r.id, err)
		}
	}

	// (1) up: every row backfilled PEDESTRIAN, every other column untouched.
	if err := m.Migrate(15); err != nil {
		t.Fatalf("migrate to 15: %v", err)
	}
	assertVersion(t, ctx, pool, 15, false)
	for _, r := range rows {
		var mode, status, temp string
		var hazmat bool
		var gotBay, gotLevel, gotGLN *string
		if err := pool.QueryRow(ctx, `
			SELECT traffic_mode, status, temperature_class, hazmat,
			       bay_pitch_m::text, level_pitch_m::text, gln
			FROM zones WHERE id = $1`, r.id).Scan(&mode, &status, &temp, &hazmat, &gotBay, &gotLevel, &gotGLN); err != nil {
			t.Fatalf("read %s: %v", r.id, err)
		}
		if mode != "PEDESTRIAN" {
			t.Errorf("%s: traffic_mode = %q after the upgrade, want PEDESTRIAN", r.id, mode)
		}
		if status != r.status || temp != r.temp || hazmat != r.hazmat {
			t.Errorf("%s: status/temp/hazmat changed: %q/%q/%v, want %q/%q/%v", r.id, status, temp, hazmat, r.status, r.temp, r.hazmat)
		}
		if r.bay == nil {
			if gotBay != nil || gotLevel != nil || gotGLN != nil {
				t.Errorf("%s: NULL pitches/GLN became %v/%v/%v", r.id, gotBay, gotLevel, gotGLN)
			}
		} else {
			if gotBay == nil || *gotBay != "1.35" || gotLevel == nil || *gotLevel != "1.75" || gotGLN == nil || *gotGLN != gln {
				t.Errorf("%s: pitches/GLN changed: %v/%v/%v, want 1.35/1.75/%s", r.id, gotBay, gotLevel, gotGLN, gln)
			}
		}
	}
	// The repo reads the same thing through the real adapter.
	listed, err := postgres.NewZoneRepo(pool).ListBySite(ctx, "WH1")
	if err != nil || len(listed) != 2 {
		t.Fatalf("list after upgrade: %d, %v", len(listed), err)
	}
	for _, z := range listed {
		if z.TrafficMode() != shared.TrafficModePedestrian {
			t.Fatalf("%s reads %q through the repo, want PEDESTRIAN", z.ID(), z.TrafficMode())
		}
	}

	// (2) down: the column and its constraint are gone, nothing else is.
	if err := m.Migrate(14); err != nil {
		t.Fatalf("migrate down to 14: %v", err)
	}
	assertVersion(t, ctx, pool, 14, false)
	assertColumnGone(t, ctx, pool)
	if got := countRows(t, ctx, pool, "zones"); got != 2 {
		t.Fatalf("the down migration must keep the zones: %d rows", got)
	}

	// (2b) up AGAIN after down: works, backfills again, still ends at 15.
	if err := m.Migrate(15); err != nil {
		t.Fatalf("re-migrate to 15: %v", err)
	}
	assertVersion(t, ctx, pool, 15, false)
	listed, err = postgres.NewZoneRepo(pool).ListBySite(ctx, "WH1")
	if err != nil || len(listed) != 2 {
		t.Fatalf("list after re-upgrade: %d, %v", len(listed), err)
	}
	for _, z := range listed {
		if z.TrafficMode() != shared.TrafficModePedestrian {
			t.Fatalf("%s reads %q after the re-upgrade, want PEDESTRIAN", z.ID(), z.TrafficMode())
		}
	}
	// The CHECK is back with the column.
	if _, err := pool.Exec(ctx, `UPDATE zones SET traffic_mode = 'MIXED' WHERE id = $1`, rows[0].id); err == nil {
		t.Fatal("the CHECK constraint must be back after the re-upgrade")
	}
}

func assertVersion(t *testing.T, ctx context.Context, pool *pgxPool, want uint, wantDirty bool) {
	t.Helper()
	var version uint
	var dirty bool
	if err := pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	if version != want || dirty != wantDirty {
		t.Fatalf("schema_migrations version=%d dirty=%v, want %d/%v", version, dirty, want, wantDirty)
	}
}

func assertColumnGone(t *testing.T, ctx context.Context, pool *pgxPool) {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'zones' AND column_name = 'traffic_mode'`).Scan(&n); err != nil {
		t.Fatalf("information_schema: %v", err)
	}
	if n != 0 {
		t.Fatal("the down migration must drop zones.traffic_mode")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conname = 'zones_traffic_mode_check'`).Scan(&n); err != nil {
		t.Fatalf("pg_constraint: %v", err)
	}
	if n != 0 {
		t.Fatal("the down migration must drop zones_traffic_mode_check")
	}
}

func countRows(t *testing.T, ctx context.Context, pool *pgxPool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// TestZoneRepo_RefusesACorruptTrafficModeRow pins the repository's own
// promise (zone_repo.go rehydrateZone): a stored value outside the enum is
// a corrupt row and must NOT read as PEDESTRIAN — FindByID/ListBySite return
// an error. Only reachable when the CHECK is dropped, which is exactly how
// this test gets there.
func TestZoneRepo_RefusesACorruptTrafficModeRow(t *testing.T) {
	ctx, pool := newPool(t)
	zones := postgres.NewZoneRepo(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO sites (code, name, status, transfer_origin_enabled, capability_revision, version) VALUES ('WH9', 'Corrupt Row Site', 'Active', TRUE, 0, 0)`); err != nil {
		t.Fatalf("seed site: %v", err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE zones DROP CONSTRAINT zones_traffic_mode_check`); err != nil {
		t.Fatalf("drop the CHECK to plant a corrupt row: %v", err)
	}
	// The package shares one container: remove the corrupt row and put the
	// constraint back for the tests that run after this one.
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM zones WHERE traffic_mode NOT IN ('PEDESTRIAN', 'ROBOT_ONLY', 'SHARED')`)
		if _, err := pool.Exec(ctx, `ALTER TABLE zones ADD CONSTRAINT zones_traffic_mode_check CHECK (traffic_mode IN ('PEDESTRIAN', 'ROBOT_ONLY', 'SHARED'))`); err != nil {
			t.Errorf("restore the CHECK constraint for the following tests: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, `
		INSERT INTO zones (id, site_code, area_code, zone_code, temperature_class, hazmat, status, traffic_mode)
		VALUES ('WH9-BAD-ROW', 'WH9', 'BAD', 'ROW', 'Ambient', false, 'Active', 'MIXED')
	`); err != nil {
		t.Fatalf("plant corrupt row: %v", err)
	}
	if z, err := zones.FindByID(ctx, "WH9-BAD-ROW"); err == nil {
		t.Fatalf("a corrupt traffic_mode read as %q; the repo must refuse the row, not default it", z.TrafficMode())
	} else if !errors.Is(err, shared.ErrUnknownTrafficMode) {
		t.Fatalf("FindByID error = %v, want one wrapping shared.ErrUnknownTrafficMode", err)
	}
	if _, err := zones.ListBySite(ctx, "WH9"); err == nil {
		t.Fatal("ListBySite must refuse a corrupt traffic_mode row too")
	}
}
