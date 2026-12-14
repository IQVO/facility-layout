package http_test

import (
	"net/http"
	"testing"
)

const oosSlot = "WH1-STOR-AMB-A07-03-02-B"

func slotOutOfService(t *testing.T, r response) (string, map[string]any) {
	t.Helper()
	var raw map[string]any
	r.decode(t, &raw)
	period, _ := raw["outOfService"].(map[string]any)
	return raw["status"].(string), period
}

func TestLocationOutOfServiceRoutes(t *testing.T) {
	t.Run("take out, read, return: status and outOfService follow", func(t *testing.T) {
		ts := newTestServer(t)
		ts.seedStorageAisle()
		ts.seedSlot(oosSlot, "PalletRack")

		resp := ts.do(http.MethodPost, "/locations/"+oosSlot+"/out-of-service-periods",
			map[string]any{"reason": "DAMAGE", "expectedBackAt": "2099-01-01T00:00:00Z"}).assertStatus(t, http.StatusOK)
		status, period := slotOutOfService(t, resp)
		if status != "UnderMaintenance" || period["reason"] != "DAMAGE" || period["expectedBackAt"] != "2099-01-01T00:00:00Z" || period["since"] == nil {
			t.Fatalf("take answered status %q period %v", status, period)
		}
		status, period = slotOutOfService(t, ts.do(http.MethodGet, "/locations/"+oosSlot, nil).assertStatus(t, http.StatusOK))
		if status != "UnderMaintenance" || period["reason"] != "DAMAGE" {
			t.Fatalf("GET status %q period %v", status, period)
		}

		resp = ts.do(http.MethodPost, "/locations/"+oosSlot+"/returns-to-service", nil).assertStatus(t, http.StatusOK)
		status, period = slotOutOfService(t, resp)
		if status != "Active" || period != nil {
			t.Fatalf("return answered status %q period %v", status, period)
		}
	})

	t.Run("expectedBackAt is optional", func(t *testing.T) {
		ts := newTestServer(t)
		ts.seedStorageAisle()
		ts.seedSlot(oosSlot, "PalletRack")
		resp := ts.do(http.MethodPost, "/locations/"+oosSlot+"/out-of-service-periods", map[string]any{"reason": "CLEANING"}).assertStatus(t, http.StatusOK)
		if _, period := slotOutOfService(t, resp); period["expectedBackAt"] != nil {
			t.Fatalf("expectedBackAt must be omitted: %v", period)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		ts := newTestServer(t)
		ts.seedStorageAisle()
		ts.seedSlot(oosSlot, "PalletRack")
		take := "/locations/" + oosSlot + "/out-of-service-periods"
		back := "/locations/" + oosSlot + "/returns-to-service"

		ts.do(http.MethodPost, take, map[string]any{"reason": "BROKEN"}).assertProblem(t, http.StatusUnprocessableEntity, "unknown-out-of-service-reason")
		ts.do(http.MethodPost, take, map[string]any{"reason": "REPAIR", "expectedBackAt": "2000-01-01T00:00:00Z"}).
			assertProblem(t, http.StatusUnprocessableEntity, "expected-back-not-after-now")
		ts.do(http.MethodPost, back, nil).assertProblem(t, http.StatusConflict, "not-out-of-service")
		ts.do(http.MethodPost, take, map[string]any{"reason": "REPAIR"}).assertStatus(t, http.StatusOK)
		ts.do(http.MethodPost, take, map[string]any{"reason": "REPAIR"}).assertProblem(t, http.StatusConflict, "already-out-of-service")
		ts.doRaw(http.MethodPost, take, "{not json").assertStatus(t, http.StatusBadRequest)
		ts.do(http.MethodPost, "/locations/nope/out-of-service-periods", map[string]any{"reason": "REPAIR"}).assertStatus(t, http.StatusBadRequest)
		ts.do(http.MethodPost, "/locations/WH1-STOR-AMB-A07-09-09-Z/returns-to-service", nil).assertStatus(t, http.StatusNotFound)

		// Decommission is legal while out of service, and stays one-way.
		ts.do(http.MethodPost, "/locations/"+oosSlot+"/decommissionings", nil).assertStatus(t, http.StatusNoContent)
		ts.do(http.MethodPost, back, nil).assertStatus(t, http.StatusConflict)
		ts.do(http.MethodPost, take, map[string]any{"reason": "REPAIR"}).assertStatus(t, http.StatusConflict)
		status, period := slotOutOfService(t, ts.do(http.MethodGet, "/locations/"+oosSlot, nil).assertStatus(t, http.StatusOK))
		if status != "Decommissioned" || period != nil {
			t.Fatalf("after decommission: status %q period %v", status, period)
		}
	})
}
