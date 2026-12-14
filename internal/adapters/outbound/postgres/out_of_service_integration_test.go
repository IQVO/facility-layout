//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/slot"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// TestPostgresSlotOutOfServiceRoundTrip proves migration 0016 against a live
// database (ADR-0052): a period (reason, since, expected back) round-trips
// with the UnderMaintenance status, returning to service clears it, a row
// stored UnderMaintenance with no period reads as reason OTHER with an
// unknown start, and the CHECKs refuse a half period, an unknown reason and
// a period on an Active row.
func TestPostgresSlotOutOfServiceRoundTrip(t *testing.T) {
	ctx, pool := newPool(t)

	sites := postgres.NewSiteRepo(pool)
	zones := postgres.NewZoneRepo(pool)
	aisles := postgres.NewAisleRepo(pool)
	types := postgres.NewLocationTypeRepo(pool)
	slots := postgres.NewSlotRepo(pool)

	s, _ := site.NewSite("WH1", "Fulfilment Centre One")
	if err := sites.Save(ctx, s); err != nil {
		t.Fatalf("site: %v", err)
	}
	z, _ := zone.NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
	if err := zones.Save(ctx, z); err != nil {
		t.Fatalf("zone: %v", err)
	}
	a, _ := aisle.NewAisle("WH1-STOR-AMB", "A07", 7, shared.TwoWay)
	if err := aisles.Save(ctx, a); err != nil {
		t.Fatalf("aisle: %v", err)
	}
	palletRack := mustLocationType(t, placement.PalletRack, 1200, 2.4)
	if err := types.Save(ctx, palletRack); err != nil {
		t.Fatalf("type: %v", err)
	}
	attrs := placement.ZoneAttributes{ZoneID: z.ID(), ZoneCode: z.ZoneCode(), TemperatureClass: z.TemperatureClass()}
	code := mustCode(t, "WH1-STOR-AMB-A07-03-02-B")
	built, err := slot.NewLocationSlot(code, palletRack, shared.Capacity{}, slot.FunctionalAttributes{}, attrs, nil)
	if err != nil {
		t.Fatalf("slot: %v", err)
	}
	if err := slots.Save(ctx, built); err != nil {
		t.Fatalf("save: %v", err)
	}

	since := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	back := since.Add(48 * time.Hour)

	t.Run("a period round-trips with UnderMaintenance", func(t *testing.T) {
		found, err := slots.FindByCode(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		if err := found.TakeOutOfService(shared.OutOfServiceDamage, &back, since); err != nil {
			t.Fatal(err)
		}
		if err := slots.Save(ctx, found); err != nil {
			t.Fatal(err)
		}
		reloaded, err := slots.FindByCode(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		period, out := reloaded.OutOfService()
		if reloaded.Status() != shared.UnderMaintenance || !out || period.Reason != shared.OutOfServiceDamage ||
			!period.Since.Equal(since) || period.ExpectedBackAt == nil || !period.ExpectedBackAt.Equal(back) {
			t.Fatalf("reloaded status %s period %+v", reloaded.Status(), period)
		}
	})

	t.Run("returning to service clears the period", func(t *testing.T) {
		found, err := slots.FindByCode(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := found.ReturnToService(); err != nil {
			t.Fatal(err)
		}
		if err := slots.Save(ctx, found); err != nil {
			t.Fatal(err)
		}
		var reason *string
		if err := pool.QueryRow(ctx, `SELECT out_of_service_reason FROM location_slots WHERE code = $1`, code.String()).Scan(&reason); err != nil {
			t.Fatal(err)
		}
		reloaded, _ := slots.FindByCode(ctx, code)
		if reason != nil || reloaded.Status() != shared.Active {
			t.Fatalf("reason column %v, status %s", reason, reloaded.Status())
		}
	})

	t.Run("a row stored UnderMaintenance with no period reads as OTHER, start unknown", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE location_slots SET status = 'UnderMaintenance' WHERE code = $1`, code.String()); err != nil {
			t.Fatal(err)
		}
		found, err := slots.FindByCode(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		period, out := found.OutOfService()
		if !out || period.Reason != shared.OutOfServiceOther || !period.Since.IsZero() {
			t.Fatalf("period %+v, out %v", period, out)
		}
		// Saving it unchanged keeps the period columns NULL.
		if err := slots.Save(ctx, found); err != nil {
			t.Fatalf("re-save: %v", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE location_slots SET status = 'Active' WHERE code = $1`, code.String()); err != nil {
			t.Fatal(err)
		}
	})

	refused := map[string]string{
		"a half period":         `UPDATE location_slots SET status = 'UnderMaintenance', out_of_service_reason = 'REPAIR' WHERE code = $1`,
		"an unknown reason":     `UPDATE location_slots SET status = 'UnderMaintenance', out_of_service_reason = 'BROKEN', out_of_service_since = now() WHERE code = $1`,
		"a period on an Active": `UPDATE location_slots SET out_of_service_reason = 'REPAIR', out_of_service_since = now() WHERE code = $1`,
	}
	for name, stmt := range refused {
		t.Run("the database refuses "+name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, stmt, code.String()); err == nil {
				t.Fatal("want a CHECK violation")
			}
		})
	}
}
