package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// tmZone is the zone the traffic-mode scenarios declare the mode of; it is
// the STOR/AMB zone of the canonical seedStorageAisle chain.
const tmZone = "WH1-STOR-AMB"

// zoneTrafficMode reads the optional trafficMode of a zone-shaped body.
func zoneTrafficMode(t *testing.T, r response) (string, bool) {
	t.Helper()
	return bodyTrafficMode(t, r.body)
}

func bodyTrafficMode(t *testing.T, body []byte) (string, bool) {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("response is not a JSON object (%v): %s", err, string(body))
	}
	v, ok := raw["trafficMode"]
	if !ok {
		return "", false
	}
	mode, isString := v.(string)
	if !isString {
		t.Fatalf("trafficMode is %T, want a string: %s", v, string(body))
	}
	return mode, true
}

// eventNames lists the names of every event the test publisher received.
func (h *testHarness) eventNames() []string {
	names := make([]string, 0, len(h.publisher.Events()))
	for _, e := range h.publisher.Events() {
		names = append(names, e.EventName())
	}
	return names
}

func (h *testHarness) retireZone(t *testing.T, zoneID string) {
	t.Helper()
	z, err := h.zones.FindByID(context.Background(), zoneID)
	if err != nil || z == nil {
		t.Fatalf("find zone %s: %v", zoneID, err)
	}
	if err := z.Decommission(); err != nil {
		t.Fatalf("decommission zone %s: %v", zoneID, err)
	}
	if err := h.zones.Save(context.Background(), z); err != nil {
		t.Fatalf("save zone %s: %v", zoneID, err)
	}
}

func (h *testHarness) assertTrafficModeEvents(t *testing.T, want int) {
	t.Helper()
	got := 0
	for _, name := range h.eventNames() {
		if name == "ZoneTrafficModeDeclared" {
			got++
		}
	}
	if got != want {
		t.Fatalf("ZoneTrafficModeDeclared published %d times, want %d: %v", got, want, h.eventNames())
	}
}

func TestDeclareZoneTrafficMode_AnswersTheZone(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()

	resp := h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "ROBOT_ONLY"}).assertStatus(t, http.StatusOK)
	var body struct {
		ZoneID          string `json:"zoneId"`
		SiteCode        string `json:"siteCode"`
		AreaCode        string `json:"areaCode"`
		ZoneCode        string `json:"zoneCode"`
		TemperatureClas string `json:"temperatureClass"`
		Hazmat          bool   `json:"hazmat"`
		Status          string `json:"status"`
		BayPitchM       float64
		LevelPitchM     float64
		TrafficMode     string `json:"trafficMode"`
	}
	resp.decode(t, &body)
	if body.ZoneID != tmZone || body.SiteCode != "WH1" || body.AreaCode != "STOR" || body.ZoneCode != "AMB" || body.Status != "Active" || body.TemperatureClas != "Ambient" || body.BayPitchM != 1.2 {
		t.Fatalf("PUT did not answer the zone: %+v", body)
	}
	if body.TrafficMode != "ROBOT_ONLY" {
		t.Fatalf("trafficMode = %q, want ROBOT_ONLY: %s", body.TrafficMode, string(resp.body))
	}
	// The answer is the GET /zones/{zoneId} shape: the same keys, in the same envelope.
	get := h.do(http.MethodGet, "/zones/"+tmZone, nil).assertStatus(t, http.StatusOK)
	if mode, ok := zoneTrafficMode(t, get); !ok || mode != "ROBOT_ONLY" {
		t.Fatalf("GET trafficMode = %q (present=%v)", mode, ok)
	}
	if !sameKeys(t, resp.body, get.body) {
		t.Fatalf("PUT body %s is not the GET shape %s", string(resp.body), string(get.body))
	}
	h.assertTrafficModeEvents(t, 1)
}

func TestDeclareZoneTrafficMode_ReDeclareWritesNothing(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "SHARED"}).assertStatus(t, http.StatusOK)
	before := h.zoneSaves()
	h.assertTrafficModeEvents(t, 1)

	resp := h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "SHARED"}).assertStatus(t, http.StatusOK)
	if mode, ok := zoneTrafficMode(t, resp); !ok || mode != "SHARED" {
		t.Fatalf("trafficMode = %q (present=%v)", mode, ok)
	}
	if h.zoneSaves() != before {
		t.Fatalf("a re-declare of the current mode saved the zone: saves went from %d to %d", before, h.zoneSaves())
	}
	h.assertTrafficModeEvents(t, 1)
}

func TestDeclareZoneTrafficMode_ChangeIsAnnounced(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "ROBOT_ONLY"}).assertStatus(t, http.StatusOK)
	h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "PEDESTRIAN"}).assertStatus(t, http.StatusOK)
	h.assertTrafficModeEvents(t, 2)
	get := h.do(http.MethodGet, "/zones/"+tmZone, nil).assertStatus(t, http.StatusOK)
	if _, ok := zoneTrafficMode(t, get); ok {
		t.Fatalf("a PEDESTRIAN zone must omit trafficMode: %s", string(get.body))
	}
}

func TestDeclareZoneTrafficMode_UnknownZone(t *testing.T) {
	h := newTestHarness(t)
	h.do(http.MethodPut, "/zones/WH1-STOR-NOPE/traffic-mode", map[string]any{"trafficMode": "ROBOT_ONLY"}).assertProblem(t, http.StatusNotFound, "zone-not-found")
	h.assertTrafficModeEvents(t, 0)
}

func TestDeclareZoneTrafficMode_RetiredZone(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	h.retireZone(t, tmZone)
	before := h.zoneSaves()

	h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "ROBOT_ONLY"}).assertProblem(t, http.StatusConflict, "already-decommissioned")
	if h.zoneSaves() != before {
		t.Fatalf("a retired zone was saved: saves went from %d to %d", before, h.zoneSaves())
	}
	h.assertTrafficModeEvents(t, 0)
}

func TestDeclareZoneTrafficMode_UnknownMode(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	for _, body := range []map[string]any{
		{"trafficMode": "TRUCK"},
		{"trafficMode": "robot_only"},
		{"trafficMode": ""},
		{},
		{"trafficMode": nil},
	} {
		resp := h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", body).assertStatus(t, http.StatusUnprocessableEntity)
		assertProblemCode(t, resp, "unknown-traffic-mode")
	}
	h.assertTrafficModeEvents(t, 0)
}

// readableTrafficModeBodies are request bodies that must reach the command,
// each with the mode the command must see. The route reads its body through
// decodeJSON like every other route (pinned on the reader itself by
// TestDecodeJSON_ReadsTheBodyAsEncodingJSONDoes), so encoding/json's reading
// applies here too: an unknown property is ignored, a key is matched
// case-insensitively and the first JSON document is read on its own.
var readableTrafficModeBodies = map[string]struct {
	body string
	want string
}{
	"an unknown property next to trafficMode":          {`{"extra":"PEDESTRIAN","trafficMode":"ROBOT_ONLY"}`, "ROBOT_ONLY"},
	"a key that differs from trafficMode by case only": {`{"TrafficMode":"SHARED"}`, "SHARED"},
	"a lower-case key":      {`{"trafficmode":"SHARED"}`, "SHARED"},
	"data after the object": {`{"trafficMode":"SHARED"} {"trafficMode":"ROBOT_ONLY"}`, "SHARED"},
}

func TestDeclareZoneTrafficMode_BodyIsReadLikeEveryOtherRoute(t *testing.T) {
	for name, tc := range readableTrafficModeBodies {
		t.Run(name, func(t *testing.T) {
			h := newTestHarness(t)
			h.seedStorageAisle()

			resp := h.doRaw(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", tc.body).assertStatus(t, http.StatusOK)
			if mode, ok := zoneTrafficMode(t, resp); !ok || mode != tc.want {
				t.Fatalf("trafficMode = %q (present=%v), want %q: the command did not see only trafficMode: %s", mode, ok, tc.want, string(resp.body))
			}
			// What the command saw is what it announced: one event, with that mode and no other.
			h.assertTrafficModeEvents(t, 1)
			events := h.publisher.Events()
			published, ok := events[len(events)-1].(shared.ZoneTrafficModeDeclared)
			if !ok || string(published.TrafficMode) != tc.want {
				t.Fatalf("the command announced %+v, want trafficMode %q", events[len(events)-1], tc.want)
			}
		})
	}
}

// unreadableBodies are the bodies no route can read: decodeJSON's single
// Decode call fails on each, so the answer is 400 malformed-request-body
// and the command is never called.
var unreadableBodies = map[string]string{
	"empty":      "",
	"not json":   `{not json`,
	"an array":   `["SHARED"]`,
	"a string":   `"ROBOT_ONLY"`,
	"wrong type": `{"trafficMode": 7}`,
}

func TestDeclareZoneTrafficMode_UnreadableBodyIsRefusedBeforeTheCommand(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	for name, body := range unreadableBodies {
		t.Run(name, func(t *testing.T) {
			before := h.zoneFinds()
			h.doRaw(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", body).assertProblem(t, http.StatusBadRequest, "malformed-request-body")
			if h.zoneFinds() != before {
				t.Fatalf("the command was called for an unreadable body: zone lookups went from %d to %d", before, h.zoneFinds())
			}
		})
	}
	h.assertTrafficModeEvents(t, 0)
}

// A bare JSON null leaves the request untouched, so the command, not the
// reader, refuses it: an empty mode is no traffic mode (422, not the reader's
// 400), the zone is never looked up for it, and nothing is saved.
func TestDeclareZoneTrafficMode_NullBodyIsRefusedByTheCommand(t *testing.T) {
	h := newTestHarness(t)
	h.seedStorageAisle()
	before := h.zoneFinds()
	h.doRaw(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", "null").assertProblem(t, http.StatusUnprocessableEntity, "unknown-traffic-mode")
	if h.zoneFinds() != before {
		t.Fatalf("a null body looked the zone up %d time(s): the mode is refused before the zone is read", h.zoneFinds()-before)
	}
	if h.zoneSaves() != 0 {
		t.Fatalf("a null body saved the zone %d time(s)", h.zoneSaves())
	}
	h.assertTrafficModeEvents(t, 0)
}

// assertProblemCode checks the problem body carries the slug as its code:
// this adapter's RFC 7807 shape identifies the category by the last segment
// of "type" and repeats the HTTP status in "status".
func assertProblemCode(t *testing.T, r response, slug string) {
	t.Helper()
	if ct := r.headers.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, want application/problem+json", ct)
	}
	var problem struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
		Detail string `json:"detail"`
	}
	r.decode(t, &problem)
	if !strings.HasSuffix(problem.Type, "/"+slug) || strings.Count(problem.Type, "/") < 3 {
		t.Fatalf("problem code = %q, want the slug %q: %s", problem.Type, slug, string(r.body))
	}
	if problem.Status != r.status || problem.Title == "" || problem.Detail == "" {
		t.Fatalf("incomplete problem body: %+v", problem)
	}
}

// sameKeys reports whether two JSON objects carry the same key set.
func sameKeys(t *testing.T, a, b []byte) bool {
	t.Helper()
	var ka, kb map[string]json.RawMessage
	if err := json.Unmarshal(a, &ka); err != nil {
		t.Fatalf("body a: %v", err)
	}
	if err := json.Unmarshal(b, &kb); err != nil {
		t.Fatalf("body b: %v", err)
	}
	if len(ka) != len(kb) {
		return false
	}
	for k := range ka {
		if _, ok := kb[k]; !ok {
			return false
		}
	}
	return true
}

// dig decodes a JSON body and walks path (object keys, or an array index as
// a string) to one nested value.
func dig(t *testing.T, body []byte, path ...string) any {
	t.Helper()
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		t.Fatalf("response is not JSON (%v): %s", err, string(body))
	}
	cur := root
	for _, key := range path {
		switch node := cur.(type) {
		case map[string]any:
			cur = node[key]
		case []any:
			idx, err := strconv.Atoi(key)
			if err != nil || idx < 0 || idx >= len(node) {
				t.Fatalf("path %v: %q is not an index of a %d-item array: %s", path, key, len(node), string(body))
			}
			cur = node[idx]
		default:
			t.Fatalf("path %v: %T has no key %q: %s", path, cur, key, string(body))
		}
	}
	return cur
}

// zoneReads are the REST reads whose body carries a zone: the path and the
// JSON path of the zone object inside the response.
var zoneReads = []struct {
	name string
	path string
	zone []string
}{
	{"get zone", "/zones/" + tmZone, nil},
	{"list zones", "/sites/WH1/zones", []string{"items", "0"}},
	{"site layout", "/sites/WH1/layout", []string{"zones", "0"}},
	{"zone grid", "/zones/" + tmZone + "/grid", []string{"zone"}},
	{"travel graph", "/zones/" + tmZone + "/travel-graph", nil},
}

func (h *testHarness) readZone(t *testing.T, path string) []byte {
	t.Helper()
	return h.do(http.MethodGet, path, nil).assertStatus(t, http.StatusOK).body
}

func TestZoneReadsCarryTheTrafficMode(t *testing.T) {
	t.Run("a PEDESTRIAN zone omits trafficMode on every read", func(t *testing.T) {
		h := newTestHarness(t)
		h.seedStorageAisle()
		for _, read := range zoneReads {
			t.Run(read.name, func(t *testing.T) {
				body := h.readZone(t, read.path)
				if mode, ok := bodyTrafficMode(t, digBytes(t, body, read.zone)); ok {
					t.Fatalf("%s carries trafficMode %q for a PEDESTRIAN zone: %s", read.path, mode, string(body))
				}
			})
		}
	})

	t.Run("a declared mode is carried on every read", func(t *testing.T) {
		h := newTestHarness(t)
		h.seedStorageAisle()
		h.do(http.MethodPut, "/zones/"+tmZone+"/traffic-mode", map[string]any{"trafficMode": "ROBOT_ONLY"}).assertStatus(t, http.StatusOK)
		for _, read := range zoneReads {
			t.Run(read.name, func(t *testing.T) {
				body := h.readZone(t, read.path)
				if mode, ok := bodyTrafficMode(t, digBytes(t, body, read.zone)); !ok || mode != "ROBOT_ONLY" {
					t.Fatalf("%s trafficMode = %q (present=%v), want ROBOT_ONLY: %s", read.path, mode, ok, string(body))
				}
			})
		}
	})

	t.Run("a list tells a declared zone from a pedestrian one", func(t *testing.T) {
		h := newTestHarness(t)
		h.seedStorageAisle()
		h.seedZone("ASRS", "R1", "Ambient", false)
		h.do(http.MethodPut, "/zones/WH1-ASRS-R1/traffic-mode", map[string]any{"trafficMode": "SHARED"}).assertStatus(t, http.StatusOK)
		var page struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		json.Unmarshal(h.readZone(t, "/sites/WH1/zones"), &page)
		modes := map[string]string{}
		for _, item := range page.Items {
			modes[string(item["zoneId"])] = string(item["trafficMode"])
		}
		if len(modes) != 2 {
			t.Fatalf("listed zones = %v, want the two registered", modes)
		}
		if modes[`"`+tmZone+`"`] != "" || modes[`"WH1-ASRS-R1"`] != `"SHARED"` {
			t.Fatalf("trafficMode per zone = %v, want the pedestrian zone without one and the shared zone SHARED", modes)
		}
	})
}

func digBytes(t *testing.T, body []byte, path []string) []byte {
	t.Helper()
	if len(path) == 0 {
		return body
	}
	raw, err := json.Marshal(dig(t, body, path...))
	if err != nil {
		t.Fatalf("re-marshal %v: %v", path, err)
	}
	return raw
}
