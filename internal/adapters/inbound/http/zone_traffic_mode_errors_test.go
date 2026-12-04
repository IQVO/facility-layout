package http

import (
	"net/http"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// TestZoneTrafficModeRefusalsAreCatalogued pins the three refusals of
// PUT /zones/{zoneId}/traffic-mode (ADR-0049) in the error table: a retired
// zone answers the already-decommissioned slug the other retired structures
// use, an unknown mode its own slug, and both are FINAL (a function of the
// request alone), so a replayed request never re-executes them.
func TestZoneTrafficModeRefusalsAreCatalogued(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		slug   string
	}{
		{"retired zone", zone.ErrZoneDecommissioned, http.StatusConflict, slugAlreadyDecommissioned},
		{"unknown mode", shared.ErrUnknownTrafficMode, http.StatusUnprocessableEntity, "unknown-traffic-mode"},
		{"unknown zone", usecases.ErrZoneNotFound, http.StatusNotFound, "zone-not-found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := categoryFor(tc.err)
			if !ok {
				t.Fatalf("%v is not in the error table", tc.err)
			}
			if c.status != tc.status || c.problem.slug != tc.slug {
				t.Fatalf("%v maps to %d %q, want %d %q", tc.err, c.status, c.problem.slug, tc.status, tc.slug)
			}
			if tc.slug != "zone-not-found" && c.problem.class != classFinal {
				t.Fatalf("%v is %s, want FINAL: a request-only refusal", tc.err, c.problem.class)
			}
		})
	}
}
