package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decodeBody is a request DTO shaped like every route's: plain fields with
// json tags.
type decodeBody struct {
	TrafficMode string `json:"trafficMode"`
}

// decodeJSONCases are the bodies decodeJSON accepts, each with the DTO it
// must produce. They are encoding/json's own reading, pinned here because
// every route of this adapter promises it: a property the DTO does not
// declare is ignored, a key is matched case-insensitively, a JSON null
// leaves the DTO untouched, and one Decode call reads the first JSON
// document and never looks at what follows it.
var decodeJSONCases = map[string]struct {
	body string
	want decodeBody
}{
	"the documented key":                         {`{"trafficMode":"ROBOT_ONLY"}`, decodeBody{"ROBOT_ONLY"}},
	"an unknown property is ignored":             {`{"extra":1,"trafficMode":"ROBOT_ONLY"}`, decodeBody{"ROBOT_ONLY"}},
	"a key that differs by case only is matched": {`{"TrafficMode":"SHARED"}`, decodeBody{"SHARED"}},
	"a lower-case key is matched":                {`{"trafficmode":"SHARED"}`, decodeBody{"SHARED"}},
	"a null leaves the DTO untouched":            {`null`, decodeBody{}},
	"data after the first document is unread":    {`{"trafficMode":"SHARED"} {"trafficMode":"ROBOT_ONLY"}`, decodeBody{"SHARED"}},
}

// unreadableDecodeBodies are the bodies decodeJSON cannot decode into the
// DTO: its Decode call fails on each, so the route answers before its
// command runs.
var unreadableDecodeBodies = map[string]string{
	"empty":      "",
	"not json":   `{not json`,
	"an array":   `["SHARED"]`,
	"a string":   `"ROBOT_ONLY"`,
	"wrong type": `{"trafficMode": 7}`,
}

func decodeRequest(body string) *http.Request {
	return httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
}

func TestDecodeJSON_ReadsTheBodyAsEncodingJSONDoes(t *testing.T) {
	for name, tc := range decodeJSONCases {
		t.Run(name, func(t *testing.T) {
			var got decodeBody
			if !decodeJSON(httptest.NewRecorder(), decodeRequest(tc.body), &got) {
				t.Fatalf("decodeJSON refused %s", tc.body)
			}
			if got != tc.want {
				t.Fatalf("decodeJSON(%s) = %+v, want %+v", tc.body, got, tc.want)
			}
		})
	}
}

func TestDecodeJSON_RefusesWhatItCannotDecode(t *testing.T) {
	for name, body := range unreadableDecodeBodies {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			var got decodeBody
			if decodeJSON(w, decodeRequest(body), &got) {
				t.Fatalf("decodeJSON accepted %s", body)
			}
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "/"+slugMalformedRequestBody) {
				t.Fatalf("decodeJSON(%s) answered %d %s, want 400 %s", body, w.Code, w.Body.String(), slugMalformedRequestBody)
			}
		})
	}
}
