package a2a

import (
	"context"
	"net/http"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// TestProblemFromUseCaseZoneTrafficModeRefusals: the two refusals the traffic
// mode adds (ADR-0049) are answered with the REST status and slug — a retired
// zone as 409 already-decommissioned, an unknown mode as 422
// unknown-traffic-mode — like every other use-case error (ADR-0043).
func TestProblemFromUseCaseZoneTrafficModeRefusals(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		slug   string
	}{
		{"retired zone", zone.ErrZoneDecommissioned, http.StatusConflict, slugAlreadyDecommissioned},
		{"unknown mode", shared.ErrUnknownTrafficMode, http.StatusUnprocessableEntity, "unknown-traffic-mode"},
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
