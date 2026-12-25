package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// TestZoneTrafficModeRefusalsCarryTheRESTSlugs: the two refusals the traffic
// mode adds (ADR-0049) leave a tool as the REST slugs — a retired zone under
// the already-decommissioned slug the other retired structures use, an
// unknown mode under its own — never as internal-error.
func TestZoneTrafficModeRefusalsCarryTheRESTSlugs(t *testing.T) {
	cases := []struct {
		name string
		err  error
		slug string
	}{
		{"retired zone", zone.ErrZoneDecommissioned, slugAlreadyDecommissioned},
		{"unknown mode", shared.ErrUnknownTrafficMode, "unknown-traffic-mode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mapError(context.Background(), tc.err)
			if got == nil || !strings.HasPrefix(got.Error(), tc.slug+": ") {
				t.Fatalf("mapError(context.Background(), %v) = %v, want the %q slug", tc.err, got, tc.slug)
			}
		})
	}
}
