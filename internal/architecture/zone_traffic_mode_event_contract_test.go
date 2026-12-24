package architecture

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"
)

// asyncDocument is apis/asyncapi.yaml parsed: its channels, its component
// messages and its component schemas, plus the raw text for the literals a
// consumer greps for.
type asyncDocument struct {
	raw      string
	channels map[string]any
	messages map[string]map[string]any
	schemas  map[string]any
}

func readAsyncDocument(t *testing.T) *asyncDocument {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "apis", "asyncapi.yaml"))
	if err != nil {
		t.Fatalf("read AsyncAPI contract: %v", err)
	}
	var doc struct {
		Channels   map[string]any `yaml:"channels"`
		Components struct {
			Messages map[string]map[string]any `yaml:"messages"`
			Schemas  map[string]any            `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse AsyncAPI contract: %v", err)
	}
	return &asyncDocument{raw: string(raw), channels: doc.Channels, messages: doc.Components.Messages, schemas: doc.Components.Schemas}
}

// channelMessages lists the messages a channel's subscribe operation
// accepts, by component name and in order.
func (d *asyncDocument) channelMessages(t *testing.T, channel string) []string {
	t.Helper()
	sub, _ := d.channels[channel].(map[string]any)["subscribe"].(map[string]any)
	msg, _ := sub["message"].(map[string]any)
	refs, _ := msg["oneOf"].([]any)
	if len(refs) == 0 {
		t.Fatalf("channel %s has no subscribe.message.oneOf", channel)
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		ref, _ := r.(map[string]any)["$ref"].(string)
		out = append(out, strings.TrimPrefix(ref, "#/components/messages/"))
	}
	return out
}

// dataProperties digs a message's data object: its properties and its
// required list.
func (d *asyncDocument) dataProperties(t *testing.T, message string) (map[string]any, []any) {
	t.Helper()
	msg, ok := d.messages[message]
	if !ok {
		t.Fatalf("AsyncAPI message %s is not declared", message)
	}
	return dataSchema(t, msg)
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func enumIs(v any, want ...string) bool {
	items, ok := v.([]any)
	if !ok || len(items) != len(want) {
		return false
	}
	for i, item := range items {
		if fmt.Sprint(item) != want[i] {
			return false
		}
	}
	return true
}

// TestZoneTrafficModeDeclaredContractIsPublished pins the ADR-0049 AsyncAPI
// contract: the ZoneTrafficModeDeclared message on BOTH channels — the
// integration topic and the analytics topic — with the published type and
// dataschema, data required [zoneId, siteCode, trafficMode,
// previousTrafficMode, declaredAt] and the enum on both mode fields, and
// ZoneRegistered unchanged (a zone is always registered PEDESTRIAN, so its
// registration event never carries the mode).
func TestZoneTrafficModeDeclaredContractIsPublished(t *testing.T) {
	d := readAsyncDocument(t)
	for _, channel := range []string{"warehouse.facility.events", "warehouse.facility.analytics"} {
		if !contains(d.channelMessages(t, channel), "zoneTrafficModeDeclared") {
			t.Errorf("channel %s does not carry zoneTrafficModeDeclared", channel)
		}
	}
	for _, want := range []string{
		"const: com.warehouse.wms.facility-layout.zone.ZoneTrafficModeDeclared",
		"const: urn:warehouse:facility-layout:events:ZoneTrafficModeDeclared:v1",
	} {
		if !strings.Contains(d.raw, want) {
			t.Errorf("AsyncAPI contract missing %q", want)
		}
	}

	props, required := d.dataProperties(t, "zoneTrafficModeDeclared")
	wantRequired := []string{"zoneId", "siteCode", "trafficMode", "previousTrafficMode", "declaredAt"}
	if len(required) != len(wantRequired) {
		t.Errorf("zoneTrafficModeDeclared requires %v, want exactly %v", required, wantRequired)
	}
	for _, name := range wantRequired {
		prop, declared := props[name].(map[string]any)
		if !declared {
			t.Errorf("zoneTrafficModeDeclared.data: property %q not declared", name)
			continue
		}
		if (name == "trafficMode" || name == "previousTrafficMode") && !enumIs(prop["enum"], "PEDESTRIAN", "ROBOT_ONLY", "SHARED") {
			t.Errorf("zoneTrafficModeDeclared.data.%s enum = %v, want [PEDESTRIAN ROBOT_ONLY SHARED]", name, prop["enum"])
		}
	}
	if len(props) != len(wantRequired) {
		t.Errorf("zoneTrafficModeDeclared.data declares %d properties, want exactly the %d required ones", len(props), len(wantRequired))
	}

	registered, _ := d.dataProperties(t, "zoneRegistered")
	if _, leaked := registered["trafficMode"]; leaked {
		t.Error("zoneRegistered must not carry trafficMode: a zone is always registered PEDESTRIAN and its mode is declared after")
	}
}

// TestZoneTrafficModeDeclaredExampleMatchesTheWireGolden pins the message's
// example to the CloudEvent the publisher emits on the integration topic,
// so an example a consumer copies can never drift from the wire.
func TestZoneTrafficModeDeclaredExampleMatchesTheWireGolden(t *testing.T) {
	d := readAsyncDocument(t)
	msg, ok := d.messages["zoneTrafficModeDeclared"]
	if !ok {
		t.Fatal("AsyncAPI message zoneTrafficModeDeclared is not declared")
	}
	examples, _ := msg["examples"].([]any)
	if len(examples) != 1 {
		t.Fatalf("zoneTrafficModeDeclared has %d examples, want exactly one", len(examples))
	}
	golden, err := os.ReadFile(filepath.Join("..", "adapters", "outbound", "kafka", "testdata", "wire", "events", "ZoneTrafficModeDeclared.json"))
	if err != nil {
		t.Fatalf("read the wire golden: %v", err)
	}
	var want any
	if err := json.Unmarshal(golden, &want); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	got := normalizeJSON(t, examples[0].(map[string]any)["payload"])
	if !reflect.DeepEqual(got, want) {
		t.Errorf("zoneTrafficModeDeclared example differs from the wire golden\n got: %v\nwant: %v", got, want)
	}
}

// TestEveryAsyncAPIExampleValidatesAgainstItsMessageSchema validates every
// example of every message against its own payload schema — the CloudEvents
// envelope plus the message's data — with the component schemas resolvable:
// an example a consumer copies must be a message the schema accepts.
func TestEveryAsyncAPIExampleValidatesAgainstItsMessageSchema(t *testing.T) {
	d := readAsyncDocument(t)
	checked := 0
	for name, msg := range d.messages {
		examples, _ := msg["examples"].([]any)
		if len(examples) == 0 {
			continue
		}
		schema := d.compiledSchema(t, msg)
		for _, e := range examples {
			example := e.(map[string]any)
			if err := schema.Validate(normalizeJSON(t, example["payload"])); err != nil {
				t.Errorf("%s example %q does not validate against its schema: %v", name, example["name"], err)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no examples found in apis/asyncapi.yaml")
	}
}

// compiledSchema resolves a message's payload schema with every
// #/components/schemas/X reference rewired to the component schemas bundled
// under $defs, so the validator needs no external loader.
func (d *asyncDocument) compiledSchema(t *testing.T, msg map[string]any) *jsonschema.Resolved {
	t.Helper()
	raw, err := json.Marshal(msg["payload"])
	if err != nil {
		t.Fatalf("marshal payload schema: %v", err)
	}
	var schemaDoc map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), "#/components/schemas/", "#/$defs/")), &schemaDoc); err != nil {
		t.Fatalf("parse payload schema: %v", err)
	}
	schemasRaw, err := json.Marshal(d.schemas)
	if err != nil {
		t.Fatalf("marshal component schemas: %v", err)
	}
	var schemas map[string]any
	if err := json.Unmarshal(schemasRaw, &schemas); err != nil {
		t.Fatalf("parse component schemas: %v", err)
	}
	schemaDoc["$defs"] = schemas
	full, err := json.Marshal(schemaDoc)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var schema jsonschema.Schema
	if err := schema.UnmarshalJSON(full); err != nil {
		t.Fatalf("compile schema: %v", err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatalf("resolve schema: %v", err)
	}
	return resolved
}
