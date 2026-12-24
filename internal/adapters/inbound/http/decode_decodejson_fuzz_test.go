package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FuzzDecodeJSONReadsTheFirstValue: any request body either decodes or is refused with an RFC 7807 400; an
// accepted body begins with one complete JSON value (this adapter reads the first document and ignores
// what follows it: lenient by design, pinned in decode_test.go and recorded in PBT.md), and a refused body
// never reaches the handler's DTO.
func FuzzDecodeJSONReadsTheFirstValue(f *testing.F) {
	for _, s := range []string{``, `{}`, `{"trafficMode":"SHARED"}`, `{} {}`, `{}}`, `[1]`, `null`, `{"a":`, `"x"`, `7`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		var dest map[string]any
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		ok := decodeJSON(rec, req, &dest)
		if ok {
			if !decodeJSONHasLeadingValue(body) {
				t.Fatalf("decodeJSON accepted %q, which does not begin with a JSON value", body)
			}
			if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
				t.Fatalf("accepted body %q also wrote a response: %d %q", body, rec.Code, rec.Body.String())
			}
			return
		}
		if dest != nil {
			t.Fatalf("refused body %q still filled the DTO: %v", body, dest)
		}
		if rec.Code != http.StatusBadRequest || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
			t.Fatalf("refused body %q answered %d %q", body, rec.Code, rec.Header().Get("Content-Type"))
		}
	})
}

// decodeJSONHasLeadingValue reports whether some prefix of body (after leading whitespace) is a complete,
// valid JSON value: the property an accepted body must have, computed without the decoder under test.
func decodeJSONHasLeadingValue(body []byte) bool {
	trimmed := bytes.TrimLeft(body, " \t\r\n")
	for end := len(trimmed); end > 0; end-- {
		if json.Valid(trimmed[:end]) {
			return true
		}
	}
	return false
}
