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
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// seedTrafficModeZone registers WH1 / STOR / AMB through the real repos so a
// test can declare a mode on a persisted zone.
func seedTrafficModeZone(t *testing.T, ctx context.Context, pool *pgxPool) {
	t.Helper()
	s, err := site.NewSite("WH1", "Fulfilment Centre One")
	if err != nil {
		t.Fatalf("build site: %v", err)
	}
	if err := postgres.NewSiteRepo(pool).Save(ctx, s); err != nil {
		t.Fatalf("save site: %v", err)
	}
	z, err := zone.NewZone("WH1", "STOR", "AMB", shared.Ambient, false)
	if err != nil {
		t.Fatalf("build zone: %v", err)
	}
	if err := postgres.NewZoneRepo(pool).Create(ctx, z); err != nil {
		t.Fatalf("create zone: %v", err)
	}
}

// TestOutbox_DeclareZoneTrafficMode_PublishFailureRollsBack proves the Save
// and the Publish of DeclareZoneTrafficMode share ONE transaction: when the
// publish fails, the mode change is not persisted either. No unit test can
// see a use case that stops using its UnitOfWork, because the in-memory
// harness wires none: only the real Postgres unit of work and outbox
// publisher can.
func TestOutbox_DeclareZoneTrafficMode_PublishFailureRollsBack(t *testing.T) {
	pool := outboxDB(t)
	ctx := context.Background()
	zones := postgres.NewZoneRepo(pool)
	seedTrafficModeZone(t, ctx, pool)

	uc := &usecases.DeclareZoneTrafficMode{
		Zones:      zones,
		Events:     postgres.NewOutboxPublisher(pool, func() string { return "evt" }, failingEncoder{}),
		Clock:      fixedClock{t: time.Now().UTC()},
		UnitOfWork: postgres.NewUnitOfWork(pool),
	}
	if _, err := uc.Execute(ctx, "WH1-STOR-AMB", "ROBOT_ONLY"); err == nil {
		t.Fatal("expected the failing encoder to fail the publish")
	}

	found, err := zones.FindByID(ctx, "WH1-STOR-AMB")
	if err != nil || found == nil {
		t.Fatalf("find zone: %v", err)
	}
	if found.TrafficMode() != shared.TrafficModePedestrian {
		t.Fatalf("mode change survived a failed publish: %q — the save and the publish are not in one unit of work", found.TrafficMode())
	}
	if got := countOutbox(t, pool, "1=1"); got != 0 {
		t.Fatalf("expected no outbox rows at all, got %d", got)
	}
}

// TestOutbox_DeclareZoneTrafficMode_CommitsZoneAndEventTogether is the green
// counterpart: a real change through the real UnitOfWork + OutboxPublisher
// commits the row and exactly one CloudEvents 1.0 ZoneTrafficModeDeclared
// outbox row, with the documented attributes, keyed and subject-ed by zoneId;
// a same-mode re-declaration through the SAME wiring adds no row and no entry.
func TestOutbox_DeclareZoneTrafficMode_CommitsZoneAndEventTogether(t *testing.T) {
	pool := outboxDB(t)
	ctx := context.Background()
	zones := postgres.NewZoneRepo(pool)
	seedTrafficModeZone(t, ctx, pool)

	at := time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	uc := &usecases.DeclareZoneTrafficMode{
		Zones: zones,
		Events: postgres.NewOutboxPublisher(pool, func() string { return "evt-mode" },
			&outboundkafka.Publisher{NewId: func() string { return "evt-mode" }}),
		Clock:      fixedClock{t: at},
		UnitOfWork: postgres.NewUnitOfWork(pool),
	}
	if _, err := uc.Execute(ctx, "WH1-STOR-AMB", "ROBOT_ONLY"); err != nil {
		t.Fatalf("declare: %v", err)
	}
	if _, err := uc.Execute(ctx, "WH1-STOR-AMB", "ROBOT_ONLY"); err != nil {
		t.Fatalf("re-declare: %v", err)
	}

	var topic, eventType string
	var key, value []byte
	if err := pool.QueryRow(ctx, `SELECT topic, event_type, key, value FROM outbox_events`).Scan(&topic, &eventType, &key, &value); err != nil {
		t.Fatalf("read the single outbox row: %v", err)
	}
	const wantType = "com.warehouse.wms.facility-layout.zone.ZoneTrafficModeDeclared"
	if topic != "warehouse.facility.events" || eventType != wantType || string(key) != "WH1-STOR-AMB" {
		t.Fatalf("outbox row: topic=%q event_type=%q key=%q", topic, eventType, key)
	}
	evt, err := cloudevents.Decode(value)
	if err != nil {
		t.Fatalf("outbox value is not a CloudEvent: %v", err)
	}
	if evt.SpecVersion() != "1.0" || evt.ID() != "evt-mode" || evt.Type() != wantType || evt.Subject() != "WH1-STOR-AMB" ||
		evt.DataSchema() != "urn:warehouse:facility-layout:events:ZoneTrafficModeDeclared:v1" || !evt.Time().Equal(at) {
		t.Fatalf("CloudEvent attributes: %s", evt.String())
	}
	var data struct {
		ZoneID              string `json:"zoneId"`
		SiteCode            string `json:"siteCode"`
		TrafficMode         string `json:"trafficMode"`
		PreviousTrafficMode string `json:"previousTrafficMode"`
		DeclaredAt          string `json:"declaredAt"`
	}
	if err := json.Unmarshal(evt.Data(), &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.ZoneID != "WH1-STOR-AMB" || data.SiteCode != "WH1" || data.TrafficMode != "ROBOT_ONLY" || data.PreviousTrafficMode != "PEDESTRIAN" || data.DeclaredAt != "2026-12-03T09:30:00Z" {
		t.Fatalf("data = %+v", data)
	}
	stored, _ := zones.FindByID(ctx, "WH1-STOR-AMB")
	if stored.TrafficMode() != shared.TrafficModeRobotOnly {
		t.Fatalf("persisted: %q", stored.TrafficMode())
	}
	if got := countOutbox(t, pool, "1=1"); got != 1 {
		t.Fatalf("expected exactly 1 outbox row after a change + a no-op, got %d", got)
	}
}
