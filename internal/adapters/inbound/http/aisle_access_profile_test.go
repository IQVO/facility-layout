package http_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// apAisle is the aisle the access-profile scenarios declare a profile on:
// the A07 aisle of the canonical seedStorageAisle chain.
const (
	apZone  = "WH1-STOR-AMB"
	apPath  = "/zones/" + apZone + "/aisles/A07/access-profile"
	apAisle = apZone + "-A07"
)

const fullProfile = `{"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","02":"STEP","06":"LIFT_HIGH"}}`

// profileOf reads the optional accessClass and levelAccess of an aisle-shaped body.
func profileOf(t *testing.T, body []byte) (class string, hasClass bool, levels map[string]string, hasLevels bool) {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("response is not a JSON object (%v): %s", err, string(body))
	}
	if v, ok := raw["accessClass"]; ok {
		hasClass = true
		if err := json.Unmarshal(v, &class); err != nil {
			t.Fatalf("accessClass is not a string: %s", string(v))
		}
	}
	if v, ok := raw["levelAccess"]; ok {
		hasLevels = true
		if err := json.Unmarshal(v, &levels); err != nil {
			t.Fatalf("levelAccess is not an object of strings: %s", string(v))
		}
	}
	return class, hasClass, levels, hasLevels
}

// doRawWithHeader sends a literal body with one extra request header.
func (ts *testServer) doRawWithHeader(method, path, body, header, value string) response {
	ts.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(header, value)
	rec := httptest.NewRecorder()
	ts.handler.ServeHTTP(rec, req)
	return response{status: rec.Code, body: rec.Body.Bytes(), headers: rec.Header()}
}

func (h *testHarness) countEvents(name string) int {
	n := 0
	for _, got := range h.eventNames() {
		if got == name {
			n++
		}
	}
	return n
}

func (h *testHarness) assertProfileEvents(t *testing.T, want int) {
	t.Helper()
	if got := h.countEvents("AisleAccessProfileDeclared"); got != want {
		t.Fatalf("AisleAccessProfileDeclared published %d times, want %d: %v", got, want, h.eventNames())
	}
}

func TestDeclareAisleAccessProfile_AnswersTheAisleWithItsProfile(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()

	resp := h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)

	class, hasClass, levels, hasLevels := profileOf(t, resp.body)
	if !hasClass || class != "LIFT_LOW" {
		t.Fatalf("accessClass = %q (present=%v), want LIFT_LOW: %s", class, hasClass, string(resp.body))
	}
	if !hasLevels || len(levels) != 3 || levels["01"] != "FLOOR" || levels["02"] != "STEP" || levels["06"] != "LIFT_HIGH" {
		t.Fatalf("levelAccess = %v (present=%v), want the three declared levels: %s", levels, hasLevels, string(resp.body))
	}
	var aisle map[string]any
	if err := json.Unmarshal(resp.body, &aisle); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]any{"aisleId": apAisle, "zoneId": apZone, "aisleCode": "A07", "status": "Active"} {
		if aisle[field] != want {
			t.Fatalf("%s = %v, want %v: it answers the aisle as GET does", field, aisle[field], want)
		}
	}
	h.assertProfileEvents(t, 1)
}

func TestDeclareAisleAccessProfile_ReadsBackOnTheAisleSurfaces(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)

	for name, path := range map[string]string{
		"get":  "/zones/" + apZone + "/aisles/A07",
		"list": "/zones/" + apZone + "/aisles",
	} {
		t.Run(name, func(t *testing.T) {
			resp := h.do(http.MethodGet, path, nil).assertStatus(t, http.StatusOK)
			if !strings.Contains(string(resp.body), `"accessClass":"LIFT_LOW"`) || !strings.Contains(string(resp.body), `"06":"LIFT_HIGH"`) {
				t.Fatalf("the declared profile is not on the aisle read: %s", string(resp.body))
			}
		})
	}
}

func TestDeclareAisleAccessProfile_RepeatIsANoOp(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	first := h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)
	// The same profile with the keys in another order is the same profile.
	second := h.doRaw(http.MethodPut, apPath, `{"levelAccess":{"06":"LIFT_HIGH","02":"STEP","01":"FLOOR"},"accessClass":"LIFT_LOW"}`).assertStatus(t, http.StatusOK)

	if string(first.body) != string(second.body) {
		t.Fatalf("a repeat answered another body:\n first: %s\nsecond: %s", string(first.body), string(second.body))
	}
	h.assertProfileEvents(t, 1)
}

func TestDeclareAisleAccessProfile_EmptyBodyObjectClears(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)

	resp := h.doRaw(http.MethodPut, apPath, `{}`).assertStatus(t, http.StatusOK)

	if _, hasClass, _, hasLevels := profileOf(t, resp.body); hasClass || hasLevels {
		t.Fatalf("a cleared aisle still shows a profile: %s", string(resp.body))
	}
	h.assertProfileEvents(t, 2)
	events := h.publisher.Events()
	cleared, ok := events[len(events)-1].(shared.AisleAccessProfileDeclared)
	if !ok || cleared.AccessClass != "" || len(cleared.LevelAccess) != 0 {
		t.Fatalf("the clear announced %+v, want an event with neither class nor levels", events[len(events)-1])
	}
	// Clearing what is already clear is a no-op.
	h.doRaw(http.MethodPut, apPath, `{}`).assertStatus(t, http.StatusOK)
	h.assertProfileEvents(t, 2)
}

func TestDeclareAisleAccessProfile_ReplacesTheWholeProfile(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)

	resp := h.doRaw(http.MethodPut, apPath, `{"levelAccess":{"03":"VNA"}}`).assertStatus(t, http.StatusOK)

	_, hasClass, levels, _ := profileOf(t, resp.body)
	if hasClass || len(levels) != 1 || levels["03"] != "VNA" {
		t.Fatalf("the second declaration merged instead of replacing: %s", string(resp.body))
	}
	h.assertProfileEvents(t, 2)
}

func TestAisleWithoutProfileReadsExactlyAsBefore(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()

	resp := h.do(http.MethodGet, "/zones/"+apZone+"/aisles/A07", nil).assertStatus(t, http.StatusOK)

	const want = `{"aisleId":"WH1-STOR-AMB-A07","zoneId":"WH1-STOR-AMB","aisleCode":"A07","sequenceHint":7,"direction":"TwoWay","status":"Active"}`
	if got := strings.TrimSpace(string(resp.body)); got != want {
		t.Fatalf("an aisle that never declared a profile reads\n got: %s\nwant: %s", got, want)
	}
	// Declaring a profile and clearing it again returns to the same bytes.
	h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)
	h.doRaw(http.MethodPut, apPath, `{}`).assertStatus(t, http.StatusOK)
	again := h.do(http.MethodGet, "/zones/"+apZone+"/aisles/A07", nil).assertStatus(t, http.StatusOK)
	if got := strings.TrimSpace(string(again.body)); got != want {
		t.Fatalf("a cleared aisle reads\n got: %s\nwant: %s", got, want)
	}
}

func TestDeclareAisleAccessProfile_UnknownClassIsRefused(t *testing.T) {
	bodies := map[string]string{
		"unknown default":        `{"accessClass":"TRUCK"}`,
		"lower-case default":     `{"accessClass":"lift_low"}`,
		"unknown level value":    `{"levelAccess":{"01":"TRUCK"}}`,
		"empty level value":      `{"levelAccess":{"01":""}}`,
		"null level value":       `{"levelAccess":{"01":null}}`,
		"valid level, bad class": `{"accessClass":"CRANE","levelAccess":{"01":"FLOOR"}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			h := newTestHarness(t)
			h.seedStorageAisle()
			h.doRaw(http.MethodPut, apPath, body).assertProblem(t, http.StatusUnprocessableEntity, "unknown-access-class")
			h.assertProfileEvents(t, 0)
		})
	}
}

func TestDeclareAisleAccessProfile_InvalidLevelKeyIsRefused(t *testing.T) {
	tooMany := make([]string, 0, 65)
	for i := 0; i < 65; i++ {
		tooMany = append(tooMany, fmt.Sprintf(`"L%02d":"STEP"`, i))
	}
	bodies := map[string]string{
		"lower-case key": `{"levelAccess":{"a1":"STEP"}}`,
		"empty key":      `{"levelAccess":{"":"STEP"}}`,
		"hyphen key":     `{"levelAccess":{"1-2":"STEP"}}`,
		"65 levels":      `{"levelAccess":{` + strings.Join(tooMany, ",") + `}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			h := newTestHarness(t)
			h.seedStorageAisle()
			h.doRaw(http.MethodPut, apPath, body).assertProblem(t, http.StatusUnprocessableEntity, "invalid-level-access")
			h.assertProfileEvents(t, 0)
		})
	}
}

func TestDeclareAisleAccessProfile_RefusalChangesNothing(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.doRaw(http.MethodPut, apPath, fullProfile).assertStatus(t, http.StatusOK)

	h.doRaw(http.MethodPut, apPath, `{"accessClass":"VNA","levelAccess":{"x":"STEP"}}`).assertProblem(t, http.StatusUnprocessableEntity, "invalid-level-access")

	resp := h.do(http.MethodGet, "/zones/"+apZone+"/aisles/A07", nil).assertStatus(t, http.StatusOK)
	if class, _, levels, _ := profileOf(t, resp.body); class != "LIFT_LOW" || len(levels) != 3 {
		t.Fatalf("a refused declaration changed the stored profile: %s", string(resp.body))
	}
	h.assertProfileEvents(t, 1)
}

func TestDeclareAisleAccessProfile_UnknownAisleIsNotFound(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.doRaw(http.MethodPut, "/zones/"+apZone+"/aisles/Z99/access-profile", fullProfile).assertProblem(t, http.StatusNotFound, "aisle-not-found")
	h.doRaw(http.MethodPut, "/zones/WH1-STOR-NOPE/aisles/A07/access-profile", fullProfile).assertProblem(t, http.StatusNotFound, "aisle-not-found")
	h.assertProfileEvents(t, 0)
}

func TestDeclareAisleAccessProfile_DecommissionedAisleIsRefused(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	a, err := h.aisles.FindByID(context.Background(), apAisle)
	if err != nil || a == nil {
		t.Fatalf("find aisle: %v", err)
	}
	if err := a.Decommission(); err != nil {
		t.Fatal(err)
	}
	if err := h.aisles.Save(context.Background(), a); err != nil {
		t.Fatal(err)
	}

	h.doRaw(http.MethodPut, apPath, fullProfile).assertProblem(t, http.StatusConflict, "already-decommissioned")
	h.assertProfileEvents(t, 0)
}

// The route reads its body like every other route (decodeJSON): a property
// the schema does not describe is ignored, not refused.
func TestDeclareAisleAccessProfile_BodyIsReadLikeEveryOtherRoute(t *testing.T) {
	bodies := map[string]string{
		"an unknown property":                    `{"extra":"VNA","accessClass":"STEP"}`,
		"an unknown property inside the profile": `{"accessClass":"STEP","levelAccess":{},"unrelated":{"x":1}}`,
		"a key that differs by case only":        `{"AccessClass":"STEP"}`,
		"data after the object":                  `{"accessClass":"STEP"} {"accessClass":"VNA"}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			h := newTestHarness(t)
			h.seedStorageAisle()
			resp := h.doRaw(http.MethodPut, apPath, body).assertStatus(t, http.StatusOK)
			if class, ok, _, _ := profileOf(t, resp.body); !ok || class != "STEP" {
				t.Fatalf("accessClass = %q (present=%v), want STEP: %s", class, ok, string(resp.body))
			}
			h.assertProfileEvents(t, 1)
		})
	}
}

func TestDeclareAisleAccessProfile_UnreadableBodyIsRefusedBeforeTheCommand(t *testing.T) {
	bodies := map[string]string{
		"empty":                    "",
		"not json":                 `{not json`,
		"an array":                 `["STEP"]`,
		"a string":                 `"STEP"`,
		"class of the wrong type":  `{"accessClass": 7}`,
		"levels of the wrong type": `{"levelAccess": ["01"]}`,
		"level value not a string": `{"levelAccess": {"01": 3}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			h := newTestHarness(t)
			h.seedStorageAisle()
			h.doRaw(http.MethodPut, apPath, body).assertProblem(t, http.StatusBadRequest, "malformed-request-body")
			h.assertProfileEvents(t, 0)
			resp := h.do(http.MethodGet, "/zones/"+apZone+"/aisles/A07", nil).assertStatus(t, http.StatusOK)
			if _, hasClass, _, hasLevels := profileOf(t, resp.body); hasClass || hasLevels {
				t.Fatalf("an unreadable body left a profile: %s", string(resp.body))
			}
		})
	}
}

// Like the other PUTs the route takes no Idempotency-Key: a request with
// none is served, and one that carries a key is served the same way and is
// never answered as a replay (the key middleware is not mounted on it).
func TestDeclareAisleAccessProfile_TakesNoIdempotencyKey(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()

	h.doRaw(http.MethodPut, apPath, `{"accessClass":"STEP"}`).assertStatus(t, http.StatusOK)
	resp := h.doRawWithHeader(http.MethodPut, apPath, `{"accessClass":"VNA"}`, "Idempotency-Key", "k-1").assertStatus(t, http.StatusOK)
	if resp.headers.Get("Idempotency-Replayed") != "" {
		t.Fatal("a PUT answered as an idempotency replay")
	}
	if class, _, _, _ := profileOf(t, resp.body); class != "VNA" {
		t.Fatalf("accessClass = %q, want VNA", class)
	}
	h.assertProfileEvents(t, 2)
}
