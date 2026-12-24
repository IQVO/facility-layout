package cloudevents

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Harness-template decision 0003: Decode must not depend on the order of the JSON members, or on a number inside `data` being
// representable as a float64. These tests use literals only, so they pass unchanged in every repo.

func envelopeMembers(data string) map[string]string {
	return map[string]string{
		"specversion":     `"1.0"`,
		"id":              `"order-test-1"`,
		"source":          `"/order/test"`,
		"type":            `"com.order.test.Happened"`,
		"datacontenttype": `"application/json"`,
		"data":            data,
	}
}

func joinMembers(members map[string]string, order []string) []byte {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range order {
		if i > 0 {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(k)
		b.Write(name)
		b.WriteByte(':')
		b.WriteString(members[k])
	}
	b.WriteByte('}')
	return []byte(b.String())
}

func TestDecodeKeepsDataWithANumberBeyondFloat64(t *testing.T) {
	for _, data := range []string{`1e700`, `1E1000`, `-1e700`, `{"weight":1E1000}`, `[1,1e999,{"a":{"b":1e400}}]`, `{"n":1.5}`} {
		// "data" first, the way a map serialised by encoding/json orders it, and the other natural orders.
		for _, order := range [][]string{
			{"data", "datacontenttype", "id", "source", "specversion", "type"},
			{"datacontenttype", "data", "id", "source", "specversion", "type"},
			{"specversion", "id", "source", "type", "data", "datacontenttype"},
			{"specversion", "id", "source", "type", "datacontenttype", "data"},
		} {
			in := joinMembers(envelopeMembers(data), order)
			e, err := Decode(in)
			if err != nil {
				t.Fatalf("Decode(%s): %v", in, err)
			}
			if e.ID() != "order-test-1" || e.Type() != "com.order.test.Happened" || e.Source() != "/order/test" {
				t.Fatalf("Decode(%s) lost an attribute: %s", in, e.String())
			}
			var got, want bytes.Buffer
			if err := json.Compact(&got, e.Data()); err != nil {
				t.Fatalf("Decode(%s): data %q is not JSON: %v", in, e.Data(), err)
			}
			_ = json.Compact(&want, []byte(data))
			if got.String() != want.String() {
				t.Fatalf("Decode(%s): data = %s, want %s", in, got.String(), want.String())
			}
		}
	}
}

func TestDecodeKeepsBase64DataWhenItComesFirst(t *testing.T) {
	in := []byte(`{"data_base64":"aGk=","id":"1","source":"/s","specversion":"1.0","type":"t.t"}`)
	e, err := Decode(in)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if string(e.Data()) != "hi" {
		t.Fatalf("data = %q, want hi", e.Data())
	}
}

func TestDecodeStillRefusesWhatIsNotAnEnvelope(t *testing.T) {
	for _, in := range []string{
		`{"data":1e700,"id":"1","source":"/s","specversion":"1.0","type":"t.t","time":1e700}`,
		`{"data":1e700,"id":"1","source":"/s","specversion":"0.3","type":"t.t"}`,
		`{"data":1e700,"id":"","source":"/s","specversion":"1.0","type":"t.t"}`,
		`{"data":1e700}`,
		`[{"data":1e700}]`,
		`{"data":1e700,"id":"1"`,
		`null`,
	} {
		if _, err := Decode([]byte(in)); !errors.Is(err, ErrNotCloudEvent) {
			t.Errorf("Decode(%s) err = %v, want ErrNotCloudEvent", in, err)
		}
	}
}

// The order of the members never changes the outcome: every permutation of a valid envelope decodes to the same
// event, whatever number `data` holds.
func TestDecodeIsIndependentOfMemberOrderProp(t *testing.T) {
	keys := []string{"specversion", "id", "source", "type", "datacontenttype", "data"}
	rapid.Check(t, func(t *rapid.T) {
		data := rapid.SampledFrom([]string{`1e700`, `{"a":1E1000}`, `[1e999]`, `"s"`, `7`, `{"k":[true,null,2.5e-400]}`, `{}`}).Draw(t, "data")
		order := rapid.Permutation(keys).Draw(t, "order")
		in := joinMembers(envelopeMembers(data), order)
		e, err := Decode(in)
		if err != nil {
			t.Fatalf("Decode(%s): %v", in, err)
		}
		if e.ID() != "order-test-1" || e.Type() != "com.order.test.Happened" {
			t.Fatalf("Decode(%s) lost an attribute: %s", in, e.String())
		}
		var got, want bytes.Buffer
		if json.Compact(&got, e.Data()) != nil || json.Compact(&want, []byte(data)) != nil || got.String() != want.String() {
			t.Fatalf("Decode(%s): data = %q, want %s", in, e.Data(), data)
		}
	})
}
