package main

import (
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
)

// TestNewServerWiresTheAisleRepositoryIntoTheProfileReads: the reads that show
// the access profile (ADR 0054) hold the composition root's aisle repository.
// GetLocationClassification gained an Aisles port: left unwired it would
// answer a nil-pointer 500 on every classification read in production while
// every test that builds its own use case passes.
func TestNewServerWiresTheAisleRepositoryIntoTheProfileReads(t *testing.T) {
	adapters := adapterSet{
		sites:      memory.NewSiteRepo(),
		zones:      memory.NewZoneRepo(),
		aisles:     memory.NewAisleRepo(),
		slots:      memory.NewSlotRepo(),
		publisher:  events.NewBufferedPublisher(),
		unitOfWork: nopUnitOfWork{},
	}
	s := newServer(adapters, memory.NewFixedClock(time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)), nil, nil)

	if s.GetLocationClassification == nil || s.GetLocationClassification.Aisles != adapters.aisles {
		t.Fatalf("GetLocationClassification.Aisles = %v, want the composition root's aisle repository", s.GetLocationClassification)
	}
	if s.GetZoneGrid.Aisles != adapters.aisles || s.GetSiteLayout.Aisles != adapters.aisles {
		t.Fatal("the zone grid and the site layout do not read the composition root's aisle repository")
	}
}
