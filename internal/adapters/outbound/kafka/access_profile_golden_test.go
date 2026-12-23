package kafka_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	outboundkafka "github.com/claudioed/facility-layout/internal/adapters/outbound/kafka"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// accessProfileLevels is the level map of the full-profile golden: the keys
// are the exact sixth segment of a location code, in sorted wire order.
var accessProfileLevels = map[string]shared.AccessClass{
	"06": shared.AccessClassLiftHigh,
	"01": shared.AccessClassFloor,
	"02": shared.AccessClassStep,
}

// accessProfileVariant is one shape of the event with its golden file suffix.
type accessProfileVariant struct {
	suffix string
	goldenCase
}

// accessProfileVariants are the three shapes of AisleAccessProfileDeclared,
// each with its data written out by hand (not derived from the encoder) and
// the golden file suffix that pins its bytes.
func accessProfileVariants() []accessProfileVariant {
	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	const p = "com.warehouse.wms.facility-layout."
	head := `{"eventName":"AisleAccessProfileDeclared","eventType":"` + p + `aisle.AisleAccessProfileDeclared","occurredAt":"` + goldenTime + `"`
	ident := `,"aisleId":"WH1-STOR-AMB-A07","zoneId":"WH1-STOR-AMB","siteCode":"WH1"`
	tail := `,"declaredAt":"` + goldenTime + `"}`
	mk := func(suffix, data string, class shared.AccessClass, levels map[string]shared.AccessClass) accessProfileVariant {
		return accessProfileVariant{suffix, goldenCase{
			name:    "AisleAccessProfileDeclared",
			event:   shared.NewAisleAccessProfileDeclared(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", class, levels),
			ceType:  p + "aisle.AisleAccessProfileDeclared",
			subject: "WH1-STOR-AMB-A07",
			key:     "WH1-STOR-AMB-A07",
			data:    data,
		}}
	}
	return []accessProfileVariant{
		mk("", head+ident+`,"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","02":"STEP","06":"LIFT_HIGH"}`+tail, shared.AccessClassLiftLow, accessProfileLevels),
		mk("_levelsOnly", head+ident+`,"levelAccess":{"06":"LIFT_HIGH"}`+tail, "", map[string]shared.AccessClass{"06": shared.AccessClassLiftHigh}),
		mk("_cleared", head+ident+tail, "", nil),
	}
}

// assertHandWritten encodes one variant on one stream and compares the key,
// the CloudEvent and the golden file with the bytes written out by hand.
func assertHandWritten(t *testing.T, dir string, enc outboundkafka.Encoder, v accessProfileVariant) {
	t.Helper()
	encoded, err := enc.Encode(context.Background(), v.event, goldenID)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if string(encoded.Key) != v.key {
		t.Errorf("key = %q, want %q", encoded.Key, v.key)
	}
	want := compact(t, []byte(goldenEvent(v.goldenCase, dir)))
	if got := compact(t, encoded.Value); got != want {
		t.Errorf("CloudEvent mismatch\n got: %s\nwant: %s", got, want)
	}
	golden, err := os.ReadFile(filepath.Join("testdata", "wire", dir, "AisleAccessProfileDeclared"+v.suffix+".json"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if compact(t, golden) != want {
		t.Errorf("golden file differs from the hand-written bytes\n got: %s", golden)
	}
}

// TestAccessProfileDeclared_BothStreamsMatchHandWrittenBytes pins the three
// shapes on the integration and the analytics stream against bytes written
// out by hand, and the golden files against the same: a golden captured from
// the encoder cannot vouch for the encoder.
func TestAccessProfileDeclared_BothStreamsMatchHandWrittenBytes(t *testing.T) {
	streams := []struct {
		dir string
		enc outboundkafka.Encoder
	}{
		{"events", &outboundkafka.Publisher{}},
		{"analytics", &outboundkafka.AnalyticsPublisher{}},
	}
	for _, s := range streams {
		for _, v := range accessProfileVariants() {
			t.Run(s.dir+"/AisleAccessProfileDeclared"+v.suffix, func(t *testing.T) {
				assertHandWritten(t, s.dir, s.enc, v)
			})
		}
	}
}

// TestAccessProfileDeclared_KeyedLikeTheAisleItsAnnouncing: the declaration
// lands on the partition of the aisle's other events, after its registration.
func TestAccessProfileDeclared_KeyedLikeTheAisle(t *testing.T) {
	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	pub := outboundkafka.NewPublisher(nil, func() string { return goldenID })
	key := func(e shared.DomainEvent) string {
		enc, err := pub.Encode(context.Background(), e, goldenID)
		if err != nil {
			t.Fatalf("Encode %s: %v", e.EventName(), err)
		}
		return string(enc.Key)
	}
	registered := key(shared.NewAisleRegistered(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "A07", 7, shared.TwoWay))
	declared := key(shared.NewAisleAccessProfileDeclared(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", shared.AccessClassVNA, nil))
	if declared != registered || declared != "WH1-STOR-AMB-A07" {
		t.Fatalf("declared key %q, registered key %q: both must be the aisle id", declared, registered)
	}
	if got := outboundkafka.SubjectOf(shared.NewAisleAccessProfileDeclared(at, "WH1-STOR-AMB-A07", "WH1-STOR-AMB", "WH1", "", nil)); got != "WH1-STOR-AMB-A07" {
		t.Fatalf("subject = %q, want the aisle id", got)
	}
}
