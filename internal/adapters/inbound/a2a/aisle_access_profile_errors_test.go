package a2a

import (
	"context"
	"net/http"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestProblemFromUseCaseAisleAccessProfileRefusals: the two refusals the
// aisle access profile adds (ADR 0054) are answered with the REST status and
// slug like every other use-case error (ADR-0043), though no skill declares a
// profile: the tables are kept equal one-for-one.
func TestProblemFromUseCaseAisleAccessProfileRefusals(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		slug   string
	}{
		{"unknown class", shared.ErrUnknownAccessClass, http.StatusUnprocessableEntity, "unknown-access-class"},
		{"invalid level access", aisle.ErrInvalidLevelAccess, http.StatusUnprocessableEntity, "invalid-level-access"},
		{"retired aisle", aisle.ErrAisleDecommissioned, http.StatusConflict, slugAlreadyDecommissioned},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := problemFromUseCase(context.Background(), tc.err)
			if p.Status != tc.status || p.Type != problemTypeBase+"/"+tc.slug {
				t.Fatalf("problem = %+v, want %d %s", p, tc.status, tc.slug)
			}
		})
	}
}
