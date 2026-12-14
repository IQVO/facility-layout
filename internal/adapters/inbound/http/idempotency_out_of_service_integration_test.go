//go:build integration

// The out-of-service transitions (ADR-0052) are keyed like decommissionings:
// a missing Idempotency-Key is refused, and a retried take-out or return
// replays the stored 200 instead of answering already-out-of-service /
// not-out-of-service. Real router, real Postgres (testcontainers).
package http_test

import (
	"net/http"
	"testing"
)

func TestIdempotency_OutOfServiceTransitions_KeyedReplayAndMissingKey(t *testing.T) {
	pool := idempotencyDB(t)
	router := newIdempotencyRouter(t, pool)
	seedLocationChain(t, router)
	if rec := idempotentPost(t, router, "/locations", "oos-slot", validSlotBody); rec.Code != http.StatusCreated {
		t.Fatalf("seed slot: %d %s", rec.Code, rec.Body.String())
	}

	for _, step := range []struct{ path, key, body string }{
		{"/locations/WH1-STOR-AMB-A07-03-02-B/out-of-service-periods", "take-out-1", `{"reason":"REPAIR"}`},
		{"/locations/WH1-STOR-AMB-A07-03-02-B/returns-to-service", "return-1", `{}`},
	} {
		if rec := idempotentPost(t, router, step.path, "", step.body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s missing key status = %d, want 400", step.path, rec.Code)
		}
		first := idempotentPost(t, router, step.path, step.key, step.body)
		if first.Code != http.StatusOK {
			t.Fatalf("%s first status = %d (body: %s)", step.path, first.Code, first.Body.String())
		}
		second := idempotentPost(t, router, step.path, step.key, step.body)
		if second.Code != first.Code || second.Body.String() != first.Body.String() {
			t.Fatalf("%s replay differs from first: %d %s", step.path, second.Code, second.Body.String())
		}
		if got := second.Header().Get("Idempotency-Replayed"); got != "true" {
			t.Fatalf("%s replay Idempotency-Replayed = %q, want true", step.path, got)
		}
	}
}
