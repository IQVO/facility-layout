//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
	outboundkafka "github.com/claudioed/facility-layout/internal/adapters/outbound/kafka"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

var legacyAnnouncedAt = time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)

type legacyClock struct{}

func (legacyClock) Now() time.Time { return legacyAnnouncedAt }

var legacyEventIDs atomic.Int64

func legacyEventID() string { return "legacy-" + strconv.FormatInt(legacyEventIDs.Add(1), 10) }

func newLegacyAnnouncer(pool *pgxpool.Pool) *usecases.AnnounceLegacyOutOfServiceSlots {
	slots := postgres.NewSlotRepo(pool)
	return &usecases.AnnounceLegacyOutOfServiceSlots{
		Slots: slots, Legacy: slots, Clock: legacyClock{},
		Events:     postgres.NewOutboxPublisher(pool, legacyEventID, &outboundkafka.Publisher{NewId: legacyEventID}),
		UnitOfWork: postgres.NewUnitOfWork(pool),
	}
}

// seedLegacySlots registers one slot per raw code on the out-of-service
// fixture's aisle and stores it with status (a row as it was before
// migration 0016: status only, no period).
func seedLegacySlots(t *testing.T, f *oosFixture, status shared.Status, raws ...string) {
	t.Helper()
	palletRack := mustLocationType(t, placement.PalletRack, 1200, 2.4)
	attrs := placement.ZoneAttributes{ZoneID: "WH1-STOR-AMB", ZoneCode: "AMB", TemperatureClass: shared.Ambient}
	for _, raw := range raws {
		built, err := slot.NewLocationSlot(mustCode(t, raw), palletRack, shared.Capacity{}, slot.FunctionalAttributes{}, attrs, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.slots.Save(f.ctx, built); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(f.ctx, `UPDATE location_slots SET status = $2 WHERE code = $1`, raw, string(status)); err != nil {
			t.Fatal(err)
		}
	}
}

// takenOutboxRows decodes every LocationSlotTakenOutOfService CloudEvent on
// the integration topic, oldest first.
func takenOutboxRows(t *testing.T, f *oosFixture) []map[string]any {
	t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT value FROM outbox_events
		WHERE topic = 'warehouse.facility.events' AND event_type LIKE '%LocationSlotTakenOutOfService' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var value []byte
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		evt, err := cloudevents.Decode(value)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		var data map[string]any
		if err := json.Unmarshal(evt.Data(), &data); err != nil {
			t.Fatal(err)
		}
		data["subject"] = evt.Subject()
		out = append(out, data)
	}
	return out
}

// TestListLegacyOutOfService_SQLFilter pins the query: UnderMaintenance with
// no period only, ordered by code, strictly after the cursor, bounded.
func TestListLegacyOutOfService_SQLFilter(t *testing.T) {
	f := newOOSFixture(t)
	seedLegacySlots(t, f, shared.UnderMaintenance, "WH1-STOR-AMB-A07-01-01-B", "WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-C")
	seedLegacySlots(t, f, shared.Decommissioned, "WH1-STOR-AMB-A07-01-01-D")
	recorded := f.load(t)
	if err := recorded.TakeOutOfService(shared.OutOfServiceRepair, nil, oosSince); err != nil {
		t.Fatal(err)
	}
	if err := f.slots.Save(f.ctx, recorded); err != nil {
		t.Fatal(err)
	}
	assertListed := func(after string, limit int, want ...string) {
		t.Helper()
		got, err := f.slots.ListLegacyOutOfService(f.ctx, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("after %q limit %d: %v, want %v", after, limit, got, want)
		}
		for i := range want {
			if got[i].String() != want[i] {
				t.Fatalf("after %q limit %d: %v, want %v", after, limit, got, want)
			}
		}
	}
	assertListed("", 10, "WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-B", "WH1-STOR-AMB-A07-01-01-C")
	assertListed("", 2, "WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-B")
	assertListed("WH1-STOR-AMB-A07-01-01-B", 10, "WH1-STOR-AMB-A07-01-01-C")
}

// TestAnnounceLegacyOutOfService_RecordsThePeriodAndOneOutboxRowOnce: the
// pass records reason OTHER since the announcement on the row and writes one
// LocationSlotTakenOutOfService CloudEvent per legacy slot; a second pass
// writes nothing.
func TestAnnounceLegacyOutOfService_RecordsThePeriodAndOneOutboxRowOnce(t *testing.T) {
	f := newOOSFixture(t)
	const legacy = "WH1-STOR-AMB-A07-01-01-A"
	seedLegacySlots(t, f, shared.UnderMaintenance, legacy)

	res, err := newLegacyAnnouncer(f.pool).Execute(context.Background())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{Announced: 1}) {
		t.Fatalf("first pass = %+v, %v", res, err)
	}
	var reason string
	var since time.Time
	if err := f.pool.QueryRow(f.ctx, `SELECT out_of_service_reason, out_of_service_since FROM location_slots WHERE code = $1`, legacy).Scan(&reason, &since); err != nil {
		t.Fatal(err)
	}
	if reason != "OTHER" || !since.Equal(legacyAnnouncedAt) {
		t.Fatalf("row period = %s since %v, want OTHER since %v", reason, since, legacyAnnouncedAt)
	}
	rows := takenOutboxRows(t, f)
	if len(rows) != 1 || rows[0]["locationCode"] != legacy || rows[0]["subject"] != legacy ||
		rows[0]["reason"] != "OTHER" || rows[0]["since"] != "2026-12-17T08:00:00Z" {
		t.Fatalf("outbox = %+v", rows)
	}
	if _, present := rows[0]["expectedBackAt"]; present {
		t.Fatalf("expectedBackAt must be absent: %+v", rows[0])
	}

	res, err = newLegacyAnnouncer(f.pool).Execute(context.Background())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{}) || len(takenOutboxRows(t, f)) != 1 {
		t.Fatalf("second pass = %+v, %v, %d rows; want nothing new", res, err, len(takenOutboxRows(t, f)))
	}
}

// TestAnnounceLegacyOutOfService_ManyReplicasPublishOncePerSlot runs the pass
// from several replicas at once: the version guard leaves exactly one
// announcement per slot and rolls the losers' outbox rows back.
func TestAnnounceLegacyOutOfService_ManyReplicasPublishOncePerSlot(t *testing.T) {
	f := newOOSFixture(t)
	codes := []string{"WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-B", "WH1-STOR-AMB-A07-01-01-C"}
	seedLegacySlots(t, f, shared.UnderMaintenance, codes...)

	const replicas = 6
	start := make(chan struct{})
	var wg sync.WaitGroup
	var announced, leftBehind atomic.Int64
	for i := 0; i < replicas; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := newLegacyAnnouncer(f.pool).Execute(context.Background())
			if err != nil {
				t.Errorf("replica pass: %v", err)
			}
			if res.LeftBehind(err) {
				leftBehind.Add(1)
			}
			announced.Add(int64(res.Announced))
		}()
	}
	close(start)
	wg.Wait()

	// No replica leaves work behind: a lost race reloads, finds the slot
	// announced, and counts it as no longer qualifying (no WARN, no retry).
	if n := leftBehind.Load(); n != 0 {
		t.Fatalf("%d replicas left work behind on a normal first boot, want 0", n)
	}
	perCode := map[any]int{}
	for _, row := range takenOutboxRows(t, f) {
		perCode[row["locationCode"]]++
	}
	for _, code := range codes {
		if perCode[code] != 1 {
			t.Fatalf("%s announced %d times, want exactly once (%v)", code, perCode[code], perCode)
		}
	}
	if announced.Load() != int64(len(codes)) {
		t.Fatalf("replicas reported %d announcements, want %d", announced.Load(), len(codes))
	}
}

// TestAnnounceLegacyOutOfService_ASlotReturnedConcurrentlyIsNotAnnounced:
// a slot returned to service between the pass's read and its write keeps
// the return (version guard) and gets no announcement.
func TestAnnounceLegacyOutOfService_ASlotReturnedConcurrentlyIsNotAnnounced(t *testing.T) {
	f := newOOSFixture(t)
	const legacy = "WH1-STOR-AMB-A07-01-01-A"
	seedLegacySlots(t, f, shared.UnderMaintenance, legacy)
	stale, err := f.slots.FindByCode(f.ctx, mustCode(t, legacy))
	if err != nil {
		t.Fatal(err)
	}
	returned, _ := f.slots.FindByCode(f.ctx, mustCode(t, legacy))
	if _, err := returned.ReturnToService(); err != nil {
		t.Fatal(err)
	}
	if err := f.slots.Save(f.ctx, returned); err != nil {
		t.Fatal(err)
	}
	loads := 0
	uc := newLegacyAnnouncer(f.pool)
	uc.Slots = staleSlots{SlotRepo: f.slots, stale: stale, loads: &loads}
	uc.Legacy = fixedLegacy{code: mustCode(t, legacy)}

	res, err := uc.Execute(context.Background())
	if err != nil || res != (usecases.LegacyOutOfServiceResult{NoLongerQualifies: 1}) || len(takenOutboxRows(t, f)) != 0 || loads != 2 {
		t.Fatalf("pass = %+v, %v, %d rows, %d loads; want 1 no longer qualifying after the reload and no announcement", res, err, len(takenOutboxRows(t, f)), loads)
	}
	if reloaded, _ := f.slots.FindByCode(f.ctx, mustCode(t, legacy)); reloaded.Status() != shared.Active {
		t.Fatalf("the return was overwritten: status %s", reloaded.Status())
	}
}

// staleSlots hands the pass the copy read before the concurrent return on
// its first load; the reload after the conflict reads the database.
type staleSlots struct {
	*postgres.SlotRepo
	stale *slot.LocationSlot
	loads *int
}

func (s staleSlots) FindByCode(ctx context.Context, code shared.LocationCode) (*slot.LocationSlot, error) {
	*s.loads++
	if *s.loads == 1 {
		return s.stale, nil
	}
	return s.SlotRepo.FindByCode(ctx, code)
}

// fixedLegacy lists one code once, as the pre-filter did before the return.
type fixedLegacy struct{ code shared.LocationCode }

func (l fixedLegacy) ListLegacyOutOfService(_ context.Context, after string, _ int) ([]shared.LocationCode, error) {
	if after != "" {
		return nil, nil
	}
	return []shared.LocationCode{l.code}, nil
}
