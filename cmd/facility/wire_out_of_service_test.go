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

// TestNewServerWiresTheOutOfServiceCommands: the composition root wires
// TakeLocationOutOfService and ReturnLocationToService (ADR-0052) over the
// SAME slot repository, publisher, clock and unit of work as the slot's
// decommission, and the composed router answers both routes. Without the
// wiring the routes would answer a nil-pointer 500 in production.
func TestNewServerWiresTheOutOfServiceCommands(t *testing.T) {
	adapters := adapterSet{
		sites:      memory.NewSiteRepo(),
		zones:      memory.NewZoneRepo(),
		aisles:     memory.NewAisleRepo(),
		slots:      memory.NewSlotRepo(),
		publisher:  events.NewBufferedPublisher(),
		unitOfWork: nopUnitOfWork{},
	}
	clock := memory.NewFixedClock(time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC))
	s := newServer(adapters, clock, nil, nil)

	take, back := s.TakeLocationOutOfService, s.ReturnLocationToService
	if take == nil || back == nil {
		t.Fatal("newServer left an out-of-service command nil")
	}
	decommission := s.DecommissionLocationSlot
	if take.Slots != decommission.Slots || back.Slots != decommission.Slots {
		t.Fatal("the out-of-service commands do not share the slot repository")
	}
	if take.Events != adapters.publisher || back.Events != adapters.publisher ||
		take.Clock != ports.Clock(clock) || back.Clock != ports.Clock(clock) ||
		take.UnitOfWork != adapters.unitOfWork || back.UnitOfWork != adapters.unitOfWork {
		t.Fatal("the out-of-service commands hold their own adapters, want the composition root's")
	}

	router := inboundhttp.NewRouter(s, nil)
	for _, path := range []string{"/locations/WH1-STOR-AMB-A07-03-02-B/out-of-service-periods", "/locations/WH1-STOR-AMB-A07-03-02-B/returns-to-service"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"reason":"REPAIR"}`)))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("POST %s on an unknown slot answered %d through the composed server, want 404: %s", path, rec.Code, rec.Body.String())
		}
	}
}
