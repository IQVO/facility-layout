//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
	outboundkafka "github.com/claudioed/facility-layout/internal/adapters/outbound/kafka"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

const accessOutboxAisle = "WH1-STOR-AMB-A07"

// seedAccessProfileAisle registers WH1 / STOR / AMB / A07 through the real
// repos so a test can declare a profile on a persisted aisle.
func seedAccessProfileAisle(t *testing.T, ctx context.Context, pool *pgxPool) {
	t.Helper()
	seedTrafficModeZone(t, ctx, pool)
	a, err := aisle.NewAisle("WH1-STOR-AMB", "A07", 7, shared.TwoWay)
	if err != nil {
		t.Fatalf("build aisle: %v", err)
	}
	if err := postgres.NewAisleRepo(pool).Create(ctx, a); err != nil {
		t.Fatalf("create aisle: %v", err)
	}
}

func accessProfileUseCase(pool *pgxPool, enc outboundkafka.Encoder, at time.Time) *usecases.DeclareAisleAccessProfile {
	return &usecases.DeclareAisleAccessProfile{
		Zones:      postgres.NewZoneRepo(pool),
		Aisles:     postgres.NewAisleRepo(pool),
		Events:     postgres.NewOutboxPublisher(pool, func() string { return "evt-access" }, enc),
		Clock:      fixedClock{t: at},
		UnitOfWork: postgres.NewUnitOfWork(pool),
	}
}

// TestOutbox_DeclareAisleAccessProfile_PublishFailureRollsBack proves the
// profile write and the Publish share ONE transaction: when the publish
// fails, the profile is not persisted either. No unit test can see a use case
// that stops using its UnitOfWork, because the in-memory harness wires none.
func TestOutbox_DeclareAisleAccessProfile_PublishFailureRollsBack(t *testing.T) {
	pool := outboxDB(t)
	ctx := context.Background()
	seedAccessProfileAisle(t, ctx, pool)

	uc := accessProfileUseCase(pool, failingEncoder{}, time.Now().UTC())
	profile := aisle.AccessProfile{Default: shared.AccessClassLiftLow, Levels: map[string]shared.AccessClass{"06": shared.AccessClassLiftHigh}}
	if _, err := uc.Execute(ctx, accessOutboxAisle, profile); err == nil {
		t.Fatal("expected the failing encoder to fail the publish")
	}

	found, err := postgres.NewAisleRepo(pool).FindByID(ctx, accessOutboxAisle)
	if err != nil || found == nil {
		t.Fatalf("find aisle: %v", err)
	}
	if !found.AccessProfile().IsEmpty() {
		t.Fatalf("the profile survived a failed publish: %+v: the write and the publish are not in one unit of work", found.AccessProfile())
	}
	if got := countOutbox(t, pool, "1=1"); got != 0 {
		t.Fatalf("expected no outbox rows at all, got %d", got)
	}
}

// TestOutbox_DeclareAisleAccessProfile_CommitsProfileAndEventTogether is the
// green counterpart: a change through the real UnitOfWork + OutboxPublisher
// commits the profile and exactly one CloudEvents 1.0 AisleAccessProfileDeclared
// outbox row, keyed and subject-ed by aisleId; a re-declaration adds none, a
// clearing adds one with neither field.
func TestOutbox_DeclareAisleAccessProfile_CommitsProfileAndEventTogether(t *testing.T) {
	pool := outboxDB(t)
	ctx := context.Background()
	seedAccessProfileAisle(t, ctx, pool)

	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	uc := accessProfileUseCase(pool, &outboundkafka.Publisher{NewId: func() string { return "evt-access" }}, at)
	profile := aisle.AccessProfile{Default: shared.AccessClassLiftLow, Levels: map[string]shared.AccessClass{"01": shared.AccessClassFloor, "06": shared.AccessClassLiftHigh}}
	for i := 0; i < 2; i++ {
		if _, err := uc.Execute(ctx, accessOutboxAisle, profile); err != nil {
			t.Fatalf("declare #%d: %v", i+1, err)
		}
	}

	var topic, eventType string
	var key, value []byte
	if err := pool.QueryRow(ctx, `SELECT topic, event_type, key, value FROM outbox_events`).Scan(&topic, &eventType, &key, &value); err != nil {
		t.Fatalf("read the single outbox row: %v", err)
	}
	const wantType = "com.warehouse.wms.facility-layout.aisle.AisleAccessProfileDeclared"
	if topic != "warehouse.facility.events" || eventType != wantType || string(key) != accessOutboxAisle {
		t.Fatalf("outbox row: topic=%q event_type=%q key=%q", topic, eventType, key)
	}
	evt, err := cloudevents.Decode(value)
	if err != nil {
		t.Fatalf("outbox value is not a CloudEvent: %v", err)
	}
	if evt.SpecVersion() != "1.0" || evt.ID() != "evt-access" || evt.Type() != wantType || evt.Subject() != accessOutboxAisle ||
		evt.DataSchema() != "urn:warehouse:facility-layout:events:AisleAccessProfileDeclared:v1" || !evt.Time().Equal(at) {
		t.Fatalf("CloudEvent attributes: %s", evt.String())
	}
	var data struct {
		AisleID     string            `json:"aisleId"`
		ZoneID      string            `json:"zoneId"`
		SiteCode    string            `json:"siteCode"`
		AccessClass string            `json:"accessClass"`
		LevelAccess map[string]string `json:"levelAccess"`
		DeclaredAt  string            `json:"declaredAt"`
	}
	if err := json.Unmarshal(evt.Data(), &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.AisleID != accessOutboxAisle || data.ZoneID != "WH1-STOR-AMB" || data.SiteCode != "WH1" || data.AccessClass != "LIFT_LOW" ||
		len(data.LevelAccess) != 2 || data.LevelAccess["01"] != "FLOOR" || data.LevelAccess["06"] != "LIFT_HIGH" || data.DeclaredAt != "2026-12-03T09:30:00Z" {
		t.Fatalf("data = %+v", data)
	}
	stored, _ := postgres.NewAisleRepo(pool).FindByID(ctx, accessOutboxAisle)
	if !stored.AccessProfile().Equal(profile) {
		t.Fatalf("persisted: %+v", stored.AccessProfile())
	}
	if got := countOutbox(t, pool, "1=1"); got != 1 {
		t.Fatalf("expected exactly 1 outbox row after a change + a no-op, got %d", got)
	}

	if _, err := uc.Execute(ctx, accessOutboxAisle, aisle.AccessProfile{}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got := countOutbox(t, pool, "1=1"); got != 2 {
		t.Fatalf("a cleared requirement must be announced: %d outbox rows, want 2", got)
	}
	cleared, _ := postgres.NewAisleRepo(pool).FindByID(ctx, accessOutboxAisle)
	if !cleared.AccessProfile().IsEmpty() {
		t.Fatalf("not cleared: %+v", cleared.AccessProfile())
	}
}

// A declaration on an aisle that does not exist writes no row and no event.
func TestOutbox_DeclareAisleAccessProfile_UnknownAisleWritesNothing(t *testing.T) {
	pool := outboxDB(t)
	ctx := context.Background()
	seedAccessProfileAisle(t, ctx, pool)
	uc := accessProfileUseCase(pool, &outboundkafka.Publisher{NewId: func() string { return "evt-access" }}, time.Now().UTC())
	if _, err := uc.Execute(ctx, "WH1-STOR-AMB-A99", aisle.AccessProfile{Default: shared.AccessClassVNA}); err == nil {
		t.Fatal("expected aisle-not-found")
	}
	if got := countOutbox(t, pool, "1=1"); got != 0 {
		t.Fatalf("outbox rows = %d, want 0", got)
	}
}
