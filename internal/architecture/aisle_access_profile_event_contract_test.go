package architecture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// accessClasses is the published vocabulary, in the order the contract lists it.
var accessClasses = []string{"FLOOR", "STEP", "LIFT_LOW", "LIFT_HIGH", "VNA"}

// TestAisleAccessProfileDeclaredContractIsPublished pins the ADR 0054
// AsyncAPI contract: the AisleAccessProfileDeclared message on BOTH channels,
// the integration topic and the analytics topic, with the published type and
// dataschema; required [aisleId, zoneId, siteCode, declaredAt]; accessClass
// and levelAccess declared and OPTIONAL (omitted when none, so a clear is
// the event with neither); the class enum on both; the level keys bounded to
// the segment alphabet and 64 entries; the declared reason for having no
// consumer yet; and AisleRegistered unchanged.
func TestAisleAccessProfileDeclaredContractIsPublished(t *testing.T) {
	d := readAsyncDocument(t)
	for _, channel := range []string{"warehouse.facility.events", "warehouse.facility.analytics"} {
		if !contains(d.channelMessages(t, channel), "aisleAccessProfileDeclared") {
			t.Errorf("channel %s does not carry aisleAccessProfileDeclared", channel)
		}
	}
	for _, want := range []string{
		"const: com.warehouse.wms.facility-layout.aisle.AisleAccessProfileDeclared",
		"const: urn:warehouse:facility-layout:events:AisleAccessProfileDeclared:v1",
	} {
		if !strings.Contains(d.raw, want) {
			t.Errorf("AsyncAPI contract missing %q", want)
		}
	}
	msg := d.messages["aisleAccessProfileDeclared"]
	if reason, _ := msg["x-no-consumer-reason"].(string); reason != "Published Language fact; consumed on demand" {
		t.Errorf("aisleAccessProfileDeclared x-no-consumer-reason = %q, want the form every unconsumed event of this contract carries", reason)
	}

	props, required := d.dataProperties(t, "aisleAccessProfileDeclared")
	wantRequired := []string{"aisleId", "zoneId", "siteCode", "declaredAt"}
	if !reflect.DeepEqual(anyStrings(required), wantRequired) {
		t.Errorf("aisleAccessProfileDeclared requires %v, want exactly %v (accessClass and levelAccess are optional)", required, wantRequired)
	}
	for _, name := range append(append([]string{}, wantRequired...), "accessClass", "levelAccess") {
		if _, declared := props[name].(map[string]any); !declared {
			t.Errorf("aisleAccessProfileDeclared.data: property %q not declared", name)
		}
	}
	if len(props) != len(wantRequired)+2 {
		t.Errorf("aisleAccessProfileDeclared.data declares %d properties, want %d", len(props), len(wantRequired)+2)
	}
	if class, _ := props["accessClass"].(map[string]any); !enumIs(class["enum"], accessClasses...) {
		t.Errorf("accessClass enum = %v, want %v", class["enum"], accessClasses)
	}
	assertLevelAccessSchema(t, props["levelAccess"])

	registered, _ := d.dataProperties(t, "aisleRegistered")
	for _, leaked := range []string{"accessClass", "levelAccess"} {
		if _, ok := registered[leaked]; ok {
			t.Errorf("aisleRegistered must not carry %s: the profile is declared after registration by its own event", leaked)
		}
	}
}

func assertLevelAccessSchema(t *testing.T, raw any) {
	t.Helper()
	levels, _ := raw.(map[string]any)
	if levels["type"] != "object" {
		t.Errorf("levelAccess type = %v, want object", levels["type"])
	}
	if got := levels["maxProperties"]; got != 64 {
		t.Errorf("levelAccess maxProperties = %v, want 64", got)
	}
	names, _ := levels["propertyNames"].(map[string]any)
	if names["pattern"] != "^[A-Z0-9]+$" {
		t.Errorf("levelAccess propertyNames pattern = %v, want ^[A-Z0-9]+$", names["pattern"])
	}
	values, _ := levels["additionalProperties"].(map[string]any)
	if !enumIs(values["enum"], accessClasses...) {
		t.Errorf("levelAccess value enum = %v, want %v", values["enum"], accessClasses)
	}
}

func anyStrings(list []any) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

// TestAisleAccessProfileDeclaredExamplesMatchTheWireGoldens pins the message's
// examples to the CloudEvents the publisher emits on the integration topic,
// one per shape (default and levels, levels only, cleared), so an example a
// consumer copies can never drift from the wire.
func TestAisleAccessProfileDeclaredExamplesMatchTheWireGoldens(t *testing.T) {
	d := readAsyncDocument(t)
	examples, _ := d.messages["aisleAccessProfileDeclared"]["examples"].([]any)
	goldens := map[string]string{
		"aisleProfileDeclared":   "AisleAccessProfileDeclared.json",
		"aisleProfileLevelsOnly": "AisleAccessProfileDeclared_levelsOnly.json",
		"aisleProfileCleared":    "AisleAccessProfileDeclared_cleared.json",
	}
	if len(examples) != len(goldens) {
		t.Fatalf("aisleAccessProfileDeclared has %d examples, want %d", len(examples), len(goldens))
	}
	for _, e := range examples {
		example, _ := e.(map[string]any)
		name, _ := example["name"].(string)
		file, ok := goldens[name]
		if !ok {
			t.Errorf("unexpected example %q", name)
			continue
		}
		golden, err := os.ReadFile(filepath.Join("..", "adapters", "outbound", "kafka", "testdata", "wire", "events", file))
		if err != nil {
			t.Fatalf("read the wire golden: %v", err)
		}
		want := jsonOf(t, golden)
		if got := normalizeJSON(t, example["payload"]); !reflect.DeepEqual(got, want) {
			t.Errorf("example %q differs from %s\n got: %v\nwant: %v", name, file, got, want)
		}
	}
}

func jsonOf(t *testing.T, raw []byte) any {
	t.Helper()
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	return out
}
