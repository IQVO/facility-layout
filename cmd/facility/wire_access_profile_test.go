package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	inboundhttp "github.com/claudioed/facility-layout/internal/adapters/inbound/http"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
	"github.com/claudioed/facility-layout/internal/application/ports"
)

// TestNewServerWiresDeclareAisleAccessProfile: the composition root wires the
// access-profile command into the HTTP server (ADR 0054) over the SAME zone
// and aisle repositories, event publisher, clock and unit of work as the
// aisle's other use cases, never a second instance of an adapter, and the
// router answers the route with it. Without the wiring the route would
// answer a nil-pointer 500 in production while every in-memory test passes.
func TestNewServerWiresDeclareAisleAccessProfile(t *testing.T) {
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

	uc := s.DeclareAisleAccessProfile
	if uc == nil {
		t.Fatal("newServer left DeclareAisleAccessProfile nil: PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile has no use case")
	}
	if uc.Zones != adapters.zones || uc.Aisles != adapters.aisles || uc.Events != adapters.publisher || uc.Clock != ports.Clock(clock) || uc.UnitOfWork != adapters.unitOfWork {
		t.Fatalf("DeclareAisleAccessProfile holds its own adapters (%T %T %T %T %T), want the composition root's", uc.Zones, uc.Aisles, uc.Events, uc.Clock, uc.UnitOfWork)
	}
	if s.RegisterAisle.Aisles != uc.Aisles || s.GetAisle.Aisles != uc.Aisles || s.SetAisleGeometry.Aisles != uc.Aisles {
		t.Fatal("the aisle use cases do not share one aisle repository")
	}

	router := inboundhttp.NewRouter(s, nil)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	call(http.MethodPost, "/sites", `{"siteCode":"WH1","name":"One"}`)
	call(http.MethodPost, "/sites/WH1/zones", `{"areaCode":"STOR","zoneCode":"AMB","temperatureClass":"Ambient","hazmat":false}`)
	call(http.MethodPost, "/zones/WH1-STOR-AMB/aisles", `{"aisleCode":"A07","sequenceHint":7,"direction":"TwoWay"}`)
	put := call(http.MethodPut, "/zones/WH1-STOR-AMB/aisles/A07/access-profile", `{"accessClass":"LIFT_LOW","levelAccess":{"06":"LIFT_HIGH"}}`)
	if put.Code != http.StatusOK {
		t.Fatalf("PUT access-profile answered %d through the composed server: %s", put.Code, put.Body.String())
	}
	if !strings.Contains(put.Body.String(), `"accessClass":"LIFT_LOW"`) {
		t.Fatalf("PUT answered %s, want the aisle with its profile", put.Body.String())
	}
	names := make([]string, 0, 4)
	for _, e := range publisher.Events() {
		names = append(names, e.EventName())
	}
	if len(names) != 4 || names[3] != "AisleAccessProfileDeclared" {
		t.Fatalf("published %v, want ... AisleAccessProfileDeclared last", names)
	}
}
