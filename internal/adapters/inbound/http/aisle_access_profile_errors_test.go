package http

import (
	"net/http"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestAisleAccessProfileRefusalsAreCatalogued pins the refusals of
// PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile (ADR 0054) in the
// error table, each with its replay class: a retired aisle answers the
// already-decommissioned slug the other retired structures use and the two
// profile refusals have their own; all three are FINAL (a function of the
// request or of a state that never un-retires), so a replayed request never
// re-executes them. A missing aisle is RETRYABLE: it may be registered later.
func TestAisleAccessProfileRefusalsAreCatalogued(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		slug   string
		class  replayClass
	}{
		{"unknown class", shared.ErrUnknownAccessClass, http.StatusUnprocessableEntity, "unknown-access-class", classFinal},
		{"invalid level access", aisle.ErrInvalidLevelAccess, http.StatusUnprocessableEntity, "invalid-level-access", classFinal},
		{"retired aisle", aisle.ErrAisleDecommissioned, http.StatusConflict, slugAlreadyDecommissioned, classFinal},
		{"unknown aisle", usecases.ErrAisleNotFound, http.StatusNotFound, "aisle-not-found", classRetryable},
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
			if c.problem.class != tc.class {
				t.Fatalf("%v is %s, want %s", tc.err, c.problem.class, tc.class)
			}
		})
	}
}
