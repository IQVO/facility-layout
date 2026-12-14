//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/slot"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// oosFixture is one registered slot in a live database.
type oosFixture struct {
	ctx   context.Context
	pool  *pgxpool.Pool
	slots *postgres.SlotRepo
	code  shared.LocationCode
}

var (
	oosSince = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	oosBack  = oosSince.Add(48 * time.Hour)
)

// TestPostgresSlotOutOfServiceRoundTrip proves migration 0016 against a live
// database (ADR-0052): a period (reason, since, expected back) round-trips
// with the UnderMaintenance status, returning to service clears it, a row
// stored UnderMaintenance with no period reads as reason OTHER with an
// unknown start, and the CHECKs refuse a half period, an unknown reason and
// a period on an Active row.
func TestPostgresSlotOutOfServiceRoundTrip(t *testing.T) {
	f := newOOSFixture(t)
	t.Run("a period round-trips with UnderMaintenance", f.periodRoundTrips)
	t.Run("returning to service clears the period", f.returnClears)
	t.Run("a row stored UnderMaintenance with no period reads as OTHER, start unknown", f.legacyRowReadsOther)
	refused := map[string]string{
		"a half period":         `UPDATE location_slots SET status = 'UnderMaintenance', out_of_service_reason = 'REPAIR' WHERE code = $1`,
		"an unknown reason":     `UPDATE location_slots SET status = 'UnderMaintenance', out_of_service_reason = 'BROKEN', out_of_service_since = now() WHERE code = $1`,
		"a period on an Active": `UPDATE location_slots SET out_of_service_reason = 'REPAIR', out_of_service_since = now() WHERE code = $1`,
	}
	for name, stmt := range refused {
		t.Run("the database refuses "+name, func(t *testing.T) {
			if _, err := f.pool.Exec(f.ctx, stmt, f.code.String()); err == nil {
				t.Fatal("want a CHECK violation")
			}
		})
	}
}

func newOOSFixture(t *testing.T) *oosFixture {
	t.Helper()
	ctx, pool := newPool(t)
	s, _ := site.NewSite("WH1", "Fulfilment Centre One")
	if err := postgres.NewSiteRepo(pool).Save(ctx, s); err != nil {
		t.Fatalf("site: %v", err)
	}
	z, _ := zone.NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
	if err := postgres.NewZoneRepo(pool).Save(ctx, z); err != nil {
		t.Fatalf("zone: %v", err)
	}
	a, _ := aisle.NewAisle("WH1-STOR-AMB", "A07", 7, shared.TwoWay)
	if err := postgres.NewAisleRepo(pool).Save(ctx, a); err != nil {
		t.Fatalf("aisle: %v", err)
	}
	palletRack := mustLocationType(t, placement.PalletRack, 1200, 2.4)
	if err := postgres.NewLocationTypeRepo(pool).Save(ctx, palletRack); err != nil {
		t.Fatalf("type: %v", err)
	}
	attrs := placement.ZoneAttributes{ZoneID: z.ID(), ZoneCode: z.ZoneCode(), TemperatureClass: z.TemperatureClass()}
	code := mustCode(t, "WH1-STOR-AMB-A07-03-02-B")
	built, err := slot.NewLocationSlot(code, palletRack, shared.Capacity{}, slot.FunctionalAttributes{}, attrs, nil)
	if err != nil {
		t.Fatalf("slot: %v", err)
	}
	slots := postgres.NewSlotRepo(pool)
	if err := slots.Save(ctx, built); err != nil {
		t.Fatalf("save: %v", err)
	}
	return &oosFixture{ctx: ctx, pool: pool, slots: slots, code: code}
}

func (f *oosFixture) load(t *testing.T) *slot.LocationSlot {
	t.Helper()
	found, err := f.slots.FindByCode(f.ctx, f.code)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (f *oosFixture) periodRoundTrips(t *testing.T) {
	found := f.load(t)
	if err := found.TakeOutOfService(shared.OutOfServiceDamage, &oosBack, oosSince); err != nil {
		t.Fatal(err)
	}
	if err := f.slots.Save(f.ctx, found); err != nil {
		t.Fatal(err)
	}
	reloaded := f.load(t)
	period, out := reloaded.OutOfService()
	if reloaded.Status() != shared.UnderMaintenance || !out || period.Reason != shared.OutOfServiceDamage || !period.Since.Equal(oosSince) {
		t.Fatalf("reloaded status %s period %+v", reloaded.Status(), period)
	}
	if period.ExpectedBackAt == nil || !period.ExpectedBackAt.Equal(oosBack) {
		t.Fatalf("expectedBackAt %v", period.ExpectedBackAt)
	}
}

func (f *oosFixture) returnClears(t *testing.T) {
	found := f.load(t)
	if _, err := found.ReturnToService(); err != nil {
		t.Fatal(err)
	}
	if err := f.slots.Save(f.ctx, found); err != nil {
		t.Fatal(err)
	}
	var reason *string
	if err := f.pool.QueryRow(f.ctx, `SELECT out_of_service_reason FROM location_slots WHERE code = $1`, f.code.String()).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reloaded := f.load(t); reason != nil || reloaded.Status() != shared.Active {
		t.Fatalf("reason column %v, status %s", reason, reloaded.Status())
	}
}

func (f *oosFixture) legacyRowReadsOther(t *testing.T) {
	f.setStatus(t, shared.UnderMaintenance)
	found := f.load(t)
	period, out := found.OutOfService()
	if !out || period.Reason != shared.OutOfServiceOther || !period.Since.IsZero() {
		t.Fatalf("period %+v, out %v", period, out)
	}
	// Saving it unchanged keeps the period columns NULL (the CHECK allows it).
	if err := f.slots.Save(f.ctx, found); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	f.setStatus(t, shared.Active)
}

func (f *oosFixture) setStatus(t *testing.T, status shared.Status) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, `UPDATE location_slots SET status = $2 WHERE code = $1`, f.code.String(), string(status)); err != nil {
		t.Fatal(err)
	}
}
