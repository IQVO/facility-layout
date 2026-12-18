package http

import (
	"encoding/json"
	"strings"
	"testing"
)

// FuzzContainsNULAgreesWithJSONStrings: containsNUL never panics on any bytes, and for a JSON string it
// agrees with the string itself (raw NUL byte or the \u0000 escape found; an escaped backslash followed by
// "u0000" is not a NUL).
func FuzzContainsNULAgreesWithJSONStrings(f *testing.F) {
	for _, s := range []string{"", "a", "a\x00b", `\u0000`, `\\u0000`, "\\\\\\u0000"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = containsNUL([]byte(s))
		doc, err := json.Marshal(s)
		if err != nil {
			t.Skip()
		}
		if got, want := containsNUL(doc), strings.ContainsRune(s, 0); got != want {
			t.Fatalf("containsNUL(%s) = %v, string contains NUL = %v", doc, got, want)
		}
	})
}
