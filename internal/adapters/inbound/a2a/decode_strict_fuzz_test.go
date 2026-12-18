package a2a

import (
	"bytes"
	"encoding/json"
	"testing"
)

// FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted
// document is one JSON value (trailing data, including a stray closing bracket, is never accepted),
// or empty (documented: an absent document decodes as the empty object).
func FuzzDecodeStrictAcceptsOnlyOneJSONValue(f *testing.F) {
	for _, s := range []string{``, `{}`, `{"a":1}`, `{} {}`, `{}}`, `{}]`, `[1]`, `null`, `{"a":`, " \f"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var dst map[string]any
		if err := decodeStrict(raw, &dst); err != nil {
			return
		}
		if !json.Valid(raw) && len(bytes.TrimSpace(raw)) != 0 {
			t.Fatalf("decodeStrict accepted invalid JSON %q", raw)
		}
	})
}
