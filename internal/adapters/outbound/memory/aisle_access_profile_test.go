package memory_test

import (
	"context"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/repocontract"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
)

// TestAisleRepoAccessProfileContract holds the in-memory twin to the same
// contract the Postgres repository must pass (ADR-0054).
func TestAisleRepoAccessProfileContract(t *testing.T) {
	repocontract.AisleAccessProfile(t,
		func(*testing.T) (ports.AisleRepo, string) { return memory.NewAisleRepo(), "WH1-STOR-AMB" },
		func(t *testing.T, repo ports.AisleRepo, a *aisle.Aisle) {
			t.Helper()
			// The in-memory store has no schema: a row "before the profile
			// existed" is an aisle that never declared one.
			if err := repo.Save(context.Background(), a); err != nil {
				t.Fatal(err)
			}
		})
}
