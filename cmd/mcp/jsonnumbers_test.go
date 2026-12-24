//go:build integration

package main

import "encoding/json"

// plainJSON re-decodes a go-sdk 1.9 structured-content map (its numbers arrive
// as json.Number) so the tests compare them as float64, like the wire format.
func plainJSON(in map[string]any) map[string]any {
	out := map[string]any{}
	raw, err := json.Marshal(in)
	if err != nil {
		return in
	}
	if json.Unmarshal(raw, &out) != nil {
		return in
	}
	return out
}
