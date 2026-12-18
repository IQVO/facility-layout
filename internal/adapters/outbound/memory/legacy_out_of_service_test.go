package memory_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// TestSlotRepoListsLegacyOutOfServiceSlotsByCode: only slots stored
// UnderMaintenance with no recorded period are listed, ordered by code,
// strictly after the cursor and bounded by the limit.
func TestSlotRepoListsLegacyOutOfServiceSlotsByCode(t *testing.T) {
	repo := memory.NewSlotRepo()
	saveWithStatus(t, repo, "WH1-STOR-AMB-A07-01-01-C", shared.UnderMaintenance)
	saveWithStatus(t, repo, "WH1-STOR-AMB-A07-01-01-A", shared.UnderMaintenance)
	saveWithStatus(t, repo, "WH1-STOR-AMB-A07-01-01-B", shared.UnderMaintenance)
	saveWithStatus(t, repo, "WH1-STOR-AMB-A07-01-01-D", shared.Active)
	saveWithStatus(t, repo, "WH1-STOR-AMB-A07-01-01-E", shared.Decommissioned)
	recorded := saveWithStatus(t, repo, "WH1-STOR-AMB-A07-01-01-F", shared.UnderMaintenance)
	recorded.RecordLegacyOutOfServicePeriod(time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC))

	assertCodes(t, mustList(t, repo, "", 0), "WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-B", "WH1-STOR-AMB-A07-01-01-C")
	assertCodes(t, mustList(t, repo, "", 2), "WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-B")
	assertCodes(t, mustList(t, repo, "WH1-STOR-AMB-A07-01-01-B", 2), "WH1-STOR-AMB-A07-01-01-C")
	assertCodes(t, mustList(t, repo, "WH1-STOR-AMB-A07-01-01-C", 2))
}

func saveWithStatus(t *testing.T, repo *memory.SlotRepo, raw string, status shared.Status) *slot.LocationSlot {
	t.Helper()
	code, err := shared.ParseLocationCode(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := slot.RehydrateLocationSlot(code, "PalletRack", placement.Storage, slot.FunctionalAttributes{}, shared.Capacity{},
		status, shared.Point3D{}, shared.Dimensions{}, nil, 1)
	if err := repo.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func mustList(t *testing.T, repo *memory.SlotRepo, after string, limit int) []shared.LocationCode {
	t.Helper()
	codes, err := repo.ListLegacyOutOfService(context.Background(), after, limit)
	if err != nil {
		t.Fatal(err)
	}
	return codes
}

func assertCodes(t *testing.T, got []shared.LocationCode, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("codes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Fatalf("codes = %v, want %v", got, want)
		}
	}
}
