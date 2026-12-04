//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// TestPostgresZoneTrafficModeRoundTrip proves migration 0015's NOT NULL
// DEFAULT 'PEDESTRIAN' traffic_mode column and its CHECK constraint against
// a live database (ADR-0049): a zone registered without a declaration reads
// PEDESTRIAN, a row written without the column reads PEDESTRIAN (the
// default), every declared mode round-trips through FindByID and
// ListBySite, and the database itself refuses a value outside
// PEDESTRIAN/ROBOT_ONLY/SHARED — and a NULL.
func TestPostgresZoneTrafficModeRoundTrip(t *testing.T) {
	ctx, pool := newPool(t)

	sites := postgres.NewSiteRepo(pool)
	zones := postgres.NewZoneRepo(pool)

	s, err := site.NewSite("WH1", "Fulfilment Centre One")
	if err != nil {
		t.Fatalf("site: %v", err)
	}
	if err := sites.Save(ctx, s); err != nil {
		t.Fatalf("save site: %v", err)
	}
	z, err := zone.NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
	if err != nil {
		t.Fatalf("zone: %v", err)
	}
	if err := zones.Create(ctx, z); err != nil {
		t.Fatalf("create zone: %v", err)
	}

	t.Run("a freshly registered zone reads PEDESTRIAN", func(t *testing.T) {
		found, err := zones.FindByID(ctx, z.ID())
		if err != nil {
			t.Fatal(err)
		}
		if found.TrafficMode() != shared.TrafficModePedestrian {
			t.Fatalf("TrafficMode = %q, want PEDESTRIAN", found.TrafficMode())
		}
	})

	t.Run("a row written without a mode reads PEDESTRIAN (the column default)", func(t *testing.T) {
		// The INSERT pre-ADR-0049 code ran: no traffic_mode column at all.
		if _, err := pool.Exec(ctx, `
			INSERT INTO zones (id, site_code, area_code, zone_code, temperature_class, hazmat, status)
			VALUES ('WH1-STOR-CHL', 'WH1', 'STOR', 'CHL', 'Chilled', false, 'Active')
		`); err != nil {
			t.Fatalf("insert a zone without a mode: %v", err)
		}
		found, err := zones.FindByID(ctx, "WH1-STOR-CHL")
		if err != nil {
			t.Fatal(err)
		}
		if found.TrafficMode() != shared.TrafficModePedestrian {
			t.Fatalf("TrafficMode = %q, want the column default PEDESTRIAN", found.TrafficMode())
		}
	})

	for _, mode := range []shared.TrafficMode{shared.TrafficModeRobotOnly, shared.TrafficModeShared, shared.TrafficModePedestrian} {
		t.Run("declared "+string(mode)+" round-trips", func(t *testing.T) {
			found, err := zones.FindByID(ctx, z.ID())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := found.DeclareTrafficMode(mode); err != nil {
				t.Fatal(err)
			}
			if err := zones.Save(ctx, found); err != nil {
				t.Fatalf("save: %v", err)
			}
			reloaded, err := zones.FindByID(ctx, z.ID())
			if err != nil {
				t.Fatal(err)
			}
			if reloaded.TrafficMode() != mode {
				t.Fatalf("FindByID: TrafficMode = %q, want %q", reloaded.TrafficMode(), mode)
			}
			listed, err := zones.ListBySite(ctx, "WH1")
			if err != nil {
				t.Fatal(err)
			}
			var sawMode bool
			for _, lz := range listed {
				if lz.ID() == z.ID() && lz.TrafficMode() == mode {
					sawMode = true
				}
			}
			if !sawMode {
				t.Fatalf("ListBySite: zone %s does not read %q", z.ID(), mode)
			}
		})
	}

	t.Run("the CHECK constraint refuses a value outside PEDESTRIAN/ROBOT_ONLY/SHARED", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE zones SET traffic_mode = 'MIXED' WHERE id = $1`, z.ID()); err == nil {
			t.Fatal("expected the zones_traffic_mode_check constraint to reject 'MIXED'")
		}
	})

	t.Run("the column refuses NULL", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE zones SET traffic_mode = NULL WHERE id = $1`, z.ID()); err == nil {
			t.Fatal("expected zones.traffic_mode NOT NULL to reject NULL")
		}
	})
}

// TestMigration0015_BackfillsEveryZoneAsPedestrian is the upgrade proof for
// ADR-0049: a zones table at schema version 14 — rows written by code that
// knew no traffic mode — migrated to 15 reads every one of those rows as
// PEDESTRIAN without any declaration, and the down migration drops the
// column cleanly.
func TestMigration0015_BackfillsEveryZoneAsPedestrian(t *testing.T) {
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
	// The pre-0015 shape: no traffic_mode column exists at version 14.
	for _, row := range [][2]string{{"STOR", "FRZ"}, {"YARD", "NORTH"}} {
		if _, err := pool.Exec(ctx, `
			INSERT INTO zones (id, site_code, area_code, zone_code, temperature_class, hazmat, status)
			VALUES ($1, 'WH1', $2, $3, 'Ambient', false, 'Active')
		`, "WH1-"+row[0]+"-"+row[1], row[0], row[1]); err != nil {
			t.Fatalf("seed zone %v: %v", row, err)
		}
	}

	if err := m.Migrate(15); err != nil {
		t.Fatalf("migrate to 15: %v", err)
	}
	zones := postgres.NewZoneRepo(pool)
	listed, err := zones.ListBySite(ctx, "WH1")
	if err != nil {
		t.Fatalf("list zones after the upgrade: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed %d zones, want 2", len(listed))
	}
	for _, lz := range listed {
		if lz.TrafficMode() != shared.TrafficModePedestrian {
			t.Fatalf("after migration 0015 zone %s reads %q, want PEDESTRIAN", lz.ID(), lz.TrafficMode())
		}
	}

	if err := m.Migrate(14); err != nil {
		t.Fatalf("migrate down to 14: %v", err)
	}
	if _, err := pool.Exec(ctx, `SELECT traffic_mode FROM zones LIMIT 1`); err == nil {
		t.Fatal("the down migration must drop zones.traffic_mode")
	}
}
