package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
)

// decodeStrictJSON reads the request body into dest and refuses everything
// the published contract of a strict route does not say: an empty or
// unreadable body, a body that is not one JSON object, an unknown field, a
// key that differs from the documented one only by case, and data after the
// object. Each is answered as 400 malformed-request-body and false is
// returned; true means dest holds the body.
//
// encoding/json alone is lenient on three of these: it ignores unknown
// fields, matches keys case-insensitively and stops at the end of the first
// document. The routes whose body predates this reader keep decodeJSON, so
// the requests they accept do not change; a route that opts into this
// reader documents the stricter contract in apis/openapi.yaml.
func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dest any) bool {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, problemBodyUnreadable, err.Error(), r.URL.Path)
		return false
	}
	if err := strictDecode(raw, dest); err != nil {
		writeProblem(w, http.StatusBadRequest, problemMalformedJSON, err.Error(), r.URL.Path)
		return false
	}
	return true
}

// strictDecode is the strict reading itself, split from the writing so a
// test can drive it without a recorder.
func strictDecode(raw []byte, dst any) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return err
	}
	if object == nil {
		return errors.New("the request body must be a JSON object")
	}
	if err := exactKeys(object, dst); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected data after the JSON document")
	}
	return nil
}

// exactKeys refuses every key of the body that is not, character for
// character, a JSON field name of dst (a struct or a pointer to one; its
// fields are read one level deep, which is all a request DTO needs).
func exactKeys(object map[string]json.RawMessage, dst any) error {
	known := jsonFieldNames(reflect.TypeOf(dst))
	for key := range object {
		if !known[key] {
			return fmt.Errorf("unknown field %q", key)
		}
	}
	return nil
}

// jsonFieldNames lists the JSON names of t's fields: the json tag's name, or
// the Go name when the tag carries none.
func jsonFieldNames(t reflect.Type) map[string]bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	names := make(map[string]bool, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" {
			name = field.Name
		}
		names[name] = true
	}
	return names
}
