//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestMigration0018_OldAislesReadAsTheZeroProfileAndDownReverts is the upgrade
// proof for ADR-0054: aisles written at schema version 17, with and without a
// centreline and one decommissioned, are migrated to 18 and still read exactly
// as before with the zero profile and no declaration; a profile can then be
// saved; the down migration drops both columns and both constraints, keeps
// every aisle, and re-running up works.
func TestMigration0018_OldAislesReadAsTheZeroProfileAndDownReverts(t *testing.T) {
	url, m := migratedTo(t, 17)
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, `INSERT INTO sites (code, name, status, transfer_origin_enabled, capability_revision, version) VALUES ('WH1', 'Fulfilment Centre One', 'Active', TRUE, 3, 4)`); err != nil {
		t.Fatalf("seed site: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO zones (id, site_code, area_code, zone_code, temperature_class, hazmat, status) VALUES ($1, 'WH1', 'STOR', 'AMB', 'Ambient', false, 'Active')`, profileZoneID); err != nil {
		t.Fatalf("seed zone: %v", err)
	}
	// The pre-0018 shape: no access_class / level_access column exists at 17.
	if _, err := pool.Exec(ctx, `
		INSERT INTO aisles (id, zone_id, aisle_code, sequence_hint, direction, status,
			centreline_start_x_m, centreline_start_y_m, centreline_start_z_m, centreline_end_x_m, centreline_end_y_m, centreline_end_z_m)
		VALUES ('WH1-STOR-AMB-A01', $1, 'A01', 1, 'TwoWay', 'Active', 0, 1.5, 0, 20, 1.5, 0),
		       ('WH1-STOR-AMB-A02', $1, 'A02', 2, 'OneWay', 'Active', NULL, NULL, NULL, NULL, NULL, NULL),
		       ('WH1-STOR-AMB-A03', $1, 'A03', 3, 'TwoWay', 'Decommissioned', NULL, NULL, NULL, NULL, NULL, NULL)
	`, profileZoneID); err != nil {
		t.Fatalf("seed aisles: %v", err)
	}

	if err := m.Migrate(18); err != nil {
		t.Fatalf("migrate to 18: %v", err)
	}
	assertVersion(t, ctx, pool, 18, false)
	repo := postgres.NewAisleRepo(pool)
	listed, err := repo.ListByZone(ctx, profileZoneID)
	if err != nil || len(listed) != 3 {
		t.Fatalf("list after the upgrade: %d, %v", len(listed), err)
	}
	for _, a := range listed {
		if got := a.AccessProfile(); !got.IsEmpty() {
			t.Errorf("%s reads %+v after the upgrade, want the zero profile", a.ID(), got)
		}
	}
	if first := listed[0]; first.Centreline().IsZero() || first.Direction() != shared.TwoWay || first.SequenceHint() != 1 {
		t.Errorf("A01 changed by the upgrade: centreline zero=%v direction=%s hint=%d", first.Centreline().IsZero(), first.Direction(), first.SequenceHint())
	}
	if listed[2].Status() != shared.Decommissioned {
		t.Errorf("A03 status = %s, want Decommissioned", listed[2].Status())
	}

	// A declaration works on an upgraded row and leaves its other columns be.
	a01 := listed[0]
	if _, err := a01.DeclareAccessProfile(aisle.AccessProfile{Default: shared.AccessClassVNA}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveAccessProfile(ctx, a01); err != nil {
		t.Fatalf("save profile on an upgraded row: %v", err)
	}
	if got, err := repo.FindByID(ctx, a01.ID()); err != nil || got.AccessProfile().Default != shared.AccessClassVNA || got.Centreline().IsZero() {
		t.Fatalf("after the declaration: %+v, %v", got, err)
	}

	// down: columns and constraints gone, aisles kept; up again works.
	if err := m.Migrate(17); err != nil {
		t.Fatalf("migrate down to 17: %v", err)
	}
	assertVersion(t, ctx, pool, 17, false)
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'aisles' AND column_name IN ('access_class', 'level_access')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the down migration must drop both columns: %d, %v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conname IN ('aisles_access_class_check', 'aisles_level_access_check')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the down migration must drop both constraints: %d, %v", n, err)
	}
	if got := countRows(t, ctx, pool, "aisles"); got != 3 {
		t.Fatalf("the down migration must keep the aisles: %d rows", got)
	}
	if err := m.Migrate(18); err != nil {
		t.Fatalf("re-migrate to 18: %v", err)
	}
	assertVersion(t, ctx, pool, 18, false)
	if again, err := repo.FindByID(ctx, a01.ID()); err != nil || !again.AccessProfile().IsEmpty() {
		t.Fatalf("after down and up the profile must be gone with the column: %+v, %v", again, err)
	}
}
