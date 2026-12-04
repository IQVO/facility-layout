package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	inboundhttp "github.com/claudioed/facility-layout/internal/adapters/inbound/http"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
)

// TestNewServerWiresDeclareZoneTrafficMode: the composition root wires the
// traffic-mode command into the HTTP server (ADR-0049) over the SAME zone
// repository, event publisher, clock and unit of work as the zone's other
// use cases — never a second instance of an adapter — and the router
// answers the route with it. Without the wiring the route would answer
// a nil-pointer 500 in production while every in-memory test passes.
func TestNewServerWiresDeclareZoneTrafficMode(t *testing.T) {
	publisher := events.NewBufferedPublisher()
	adapters := adapterSet{
		sites:      memory.NewSiteRepo(),
		zones:      memory.NewZoneRepo(),
		aisles:     memory.NewAisleRepo(),
		slots:      memory.NewSlotRepo(),
		publisher:  publisher,
		unitOfWork: nopUnitOfWork{},
	}
	clock := memory.NewFixedClock(time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC))
	s := newServer(adapters, clock, nil, nil)

	uc := s.DeclareZoneTrafficMode
	if uc == nil {
		t.Fatal("newServer left DeclareZoneTrafficMode nil: PUT /zones/{zoneId}/traffic-mode has no use case")
	}
	if uc.Zones != adapters.zones || uc.Events != adapters.publisher || uc.Clock != ports.Clock(clock) || uc.UnitOfWork != adapters.unitOfWork {
		t.Fatalf("DeclareZoneTrafficMode holds its own adapters (%T %T %T %T), want the composition root's", uc.Zones, uc.Events, uc.Clock, uc.UnitOfWork)
	}
	assertZoneUseCasesShareAdapters(t, s, uc)
	assertTrafficModeRouteAnswers(t, s, publisher)
}

// assertZoneUseCasesShareAdapters checks the command and the zone reads sit
// on one repository and one publisher.
func assertZoneUseCasesShareAdapters(t *testing.T, s *inboundhttp.Server, uc *usecases.DeclareZoneTrafficMode) {
	t.Helper()
	if s.RegisterZone.Zones != uc.Zones || s.GetZone.Zones != uc.Zones || s.ListZones.Zones != uc.Zones {
		t.Fatal("the zone use cases do not share one zone repository")
	}
	if s.RegisterZone.Events != uc.Events {
		t.Fatal("the zone use cases do not share one event publisher")
	}
}

// assertTrafficModeRouteAnswers drives the registered route through the
// composed server: the zone is declared and the event published.
func assertTrafficModeRouteAnswers(t *testing.T, s *inboundhttp.Server, publisher *events.BufferedPublisher) {
	t.Helper()
	router := inboundhttp.NewRouter(s, nil)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	call(http.MethodPost, "/sites", `{"siteCode":"WH1","name":"One"}`)
	call(http.MethodPost, "/sites/WH1/zones", `{"areaCode":"STOR","zoneCode":"AMB","temperatureClass":"Ambient","hazmat":false}`)
	put := call(http.MethodPut, "/zones/WH1-STOR-AMB/traffic-mode", `{"trafficMode":"ROBOT_ONLY"}`)
	if put.Code != http.StatusOK {
		t.Fatalf("PUT /zones/{zoneId}/traffic-mode answered %d through the composed server: %s", put.Code, put.Body.String())
	}
	var answered map[string]any
	if err := json.Unmarshal(put.Body.Bytes(), &answered); err != nil {
		t.Fatal(err)
	}
	if answered["trafficMode"] != "ROBOT_ONLY" || answered["zoneId"] != "WH1-STOR-AMB" {
		t.Fatalf("PUT answered %v", answered)
	}
	published := publisher.Events()
	names := make([]string, 0, len(published))
	for _, e := range published {
		names = append(names, e.EventName())
	}
	if len(names) != 3 || names[2] != "ZoneTrafficModeDeclared" {
		t.Fatalf("published %v, want SiteRegistered, ZoneRegistered, ZoneTrafficModeDeclared", names)
	}
}

// nopUnitOfWork is a unit of work that just runs the function, as the
// in-memory configuration does.
type nopUnitOfWork struct{}

func (nopUnitOfWork) Execute(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
