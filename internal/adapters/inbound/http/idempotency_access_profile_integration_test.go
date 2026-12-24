//go:build integration

package http_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	inboundhttp "github.com/claudioed/facility-layout/internal/adapters/inbound/http"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
)

func idempotentPut(t *testing.T, router http.Handler, path, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set(inboundhttp.IdempotencyKeyHeader, key)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile is naturally
// idempotent (a repeat of the profile the aisle has changes and publishes
// nothing), so, like the geometry and handling-unit PUTs, the key middleware
// is not mounted on it. Through the REAL router over a REAL database:
//   - a request with no key is served, not refused as idempotency-key-required;
//   - a request that carries a key is executed every time: no key row is
//     recorded and a second request under the same key but another body is
//     applied, not answered as a replay or as idempotency-key-reused;
//   - exactly the changes are announced, nothing for the repeat.
func TestIdempotency_AccessProfilePut_TakesNoKey(t *testing.T) {
	pool := idempotencyDB(t)
	publisher := events.NewBufferedPublisher()
	router := newIdempotencyRouterPublishing(t, pool, publisher)
	idempotentPost(t, router, "/sites", "ap-site", validSiteBody)
	idempotentPost(t, router, "/sites/WH1/zones", "ap-zone",
		`{"areaCode":"STOR","zoneCode":"AMB","temperatureClass":"Ambient","hazmat":false}`)
	idempotentPost(t, router, "/zones/WH1-STOR-AMB/aisles", "ap-aisle",
		`{"aisleCode":"A07","sequenceHint":7,"direction":"TwoWay"}`)
	keysBefore := countRows(t, pool, "idempotency_keys")
	const path = "/zones/WH1-STOR-AMB/aisles/A07/access-profile"

	noKey := idempotentPut(t, router, path, "", `{"accessClass":"STEP"}`)
	if noKey.Code != http.StatusOK {
		t.Fatalf("a PUT without a key answered %d, want 200 (body: %s)", noKey.Code, noKey.Body.String())
	}
	keyed := idempotentPut(t, router, path, "ap-key-1", `{"accessClass":"LIFT_LOW","levelAccess":{"06":"LIFT_HIGH"}}`)
	if keyed.Code != http.StatusOK || keyed.Header().Get("Idempotency-Replayed") != "" {
		t.Fatalf("a keyed PUT answered %d replayed=%q (body: %s)", keyed.Code, keyed.Header().Get("Idempotency-Replayed"), keyed.Body.String())
	}
	other := idempotentPut(t, router, path, "ap-key-1", `{"accessClass":"VNA"}`)
	if other.Code != http.StatusOK || !strings.Contains(other.Body.String(), `"accessClass":"VNA"`) {
		t.Fatalf("the same key with another body answered %d (body: %s), want it applied", other.Code, other.Body.String())
	}
	repeat := idempotentPut(t, router, path, "ap-key-2", `{"accessClass":"VNA"}`)
	if repeat.Code != http.StatusOK {
		t.Fatalf("a repeat answered %d (body: %s)", repeat.Code, repeat.Body.String())
	}

	if got := countRows(t, pool, "idempotency_keys"); got != keysBefore {
		t.Fatalf("idempotency_keys rows = %d, want %d: a PUT must not record a key", got, keysBefore)
	}
	declared := 0
	for _, e := range publisher.Events() {
		if e.EventName() == "AisleAccessProfileDeclared" {
			declared++
		}
	}
	if declared != 3 {
		t.Fatalf("%d AisleAccessProfileDeclared events, want 3: one per change and none for the repeat", declared)
	}
}
