package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestAisleAccessProfileRefusalsCarryTheRESTSlugs: the two refusals the
// aisle access profile adds (ADR 0054) leave a tool as the REST slugs, never
// as internal-error, even though no tool declares a profile: the tables are
// kept equal one-for-one.
func TestAisleAccessProfileRefusalsCarryTheRESTSlugs(t *testing.T) {
	cases := []struct {
		name string
		err  error
		slug string
	}{
		{"unknown class", shared.ErrUnknownAccessClass, "unknown-access-class"},
		{"invalid level access", aisle.ErrInvalidLevelAccess, "invalid-level-access"},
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
