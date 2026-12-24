package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	inboundkafka "github.com/claudioed/facility-layout/internal/adapters/inbound/kafka"
	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
)

// fuzzAnalyticsTypes are the eight CloudEvents types the analytics consumer projects, plus one it must
// ignore. The fuzzer picks one by index so a mutated payload reaches every decode path.
var fuzzAnalyticsTypes = []string{
	prefix + "site.SiteRegistered",
	prefix + "zone.ZoneRegistered",
	prefix + "aisle.AisleRegistered",
	prefix + "locationtype.LocationTypeRegistered",
	prefix + "placementrule.PlacementRuleDefined",
	prefix + "locationslot.LocationSlotRegistered",
	prefix + "locationslot.LocationSlotDecommissioned",
	prefix + "locationslot.FacilityLayoutImported",
	"com.warehouse.wms.somebody.else.Unrelated",
}

// fuzzDataDecodeErrPrefix is the text of the one error HandleMessage may return for a well-formed
// CloudEvent: the data payload is not the JSON object the projection reads.
const fuzzDataDecodeErrPrefix = "analytics: decode data:"

// fuzzEnvelope builds a valid structured-mode CloudEvents 1.0 message around any data bytes.
func fuzzEnvelope(id, typ string, data []byte) []byte {
	env := map[string]any{
		"specversion": "1.0", "id": id, "source": "/fuzz", "type": typ,
		"time": "2026-10-08T14:00:00Z", "datacontenttype": "application/json",
	}
	if json.Valid(data) {
		env["data"] = json.RawMessage(data)
	} else {
		env["data"] = string(data)
	}
	b, err := json.Marshal(env)
	if err != nil {
		return nil
	}
	return b
}

func fuzzAnalyticsConsumer() (*inboundkafka.AnalyticsConsumer, *fakeProjection, *fakeProcessed) {
	proj, processed := &fakeProjection{}, newFakeProcessed()
	return &inboundkafka.AnalyticsConsumer{Projection: proj, Processed: processed}, proj, processed
}

// fuzzWire mirrors the documented wire contract of an analytics payload (the domain events' camelCase JSON):
// the fields the projection reads, with their JSON types. A payload that unmarshals into it is one the
// consumer must project; one that does not is poison.
type fuzzWire struct {
	SiteCode      string `json:"siteCode"`
	ZoneID        string `json:"zoneId"`
	AisleID       string `json:"aisleId"`
	LocationCode  string `json:"locationCode"`
	LocationType  string `json:"locationType"`
	RuleID        string `json:"ruleId"`
	RowsSubmitted int    `json:"rowsSubmitted"`
	SlotsImported int    `json:"slotsImported"`
	RowsRejected  int    `json:"rowsRejected"`
}

// fuzzReadable reports whether data, as fuzzEnvelope carries it, is a payload matching the wire contract.
func fuzzReadable(data []byte) bool {
	var w fuzzWire
	return json.Valid(data) && json.Unmarshal(data, &w) == nil
}

// fuzzClassifiedOutcome reports whether err is an outcome HandleMessage may legitimately return with
// never-failing fakes: nil, a message that is not a CloudEvent (dead-lettered at once), or data that is
// not the JSON object the projection reads (retried, then dead-lettered: see PBT.md, Observations).
func fuzzClassifiedOutcome(err error) bool {
	return err == nil ||
		errors.Is(err, cloudevents.ErrNotCloudEvent) ||
		strings.HasPrefix(err.Error(), fuzzDataDecodeErrPrefix)
}

// FuzzAnalyticsConsumerHandleEventData: a well-formed CloudEvent around ANY data never panics the consumer;
// the outcome is nil or a classified poison error; a payload that matches the wire contract is projected
// exactly once and any other is not projected at all; a failed message is never marked processed; an
// unrelated type is acknowledged untouched; and the same message delivered twice projects at most once.
func FuzzAnalyticsConsumerHandleEventData(f *testing.F) {
	f.Add(uint8(0), "ev-1", []byte(`{"siteCode":"WH1"}`))
	f.Add(uint8(2), "ev-2", []byte(`{"aisleId":"WH1-STOR-AMB-A07","zoneId":"WH1-STOR-AMB"}`))
	f.Add(uint8(5), "ev-3", []byte(`{"locationCode":"WH1-STOR-AMB-A07-03-02-B"}`))
	f.Add(uint8(7), "ev-4", []byte(`{"rowsSubmitted":10,"slotsImported":9,"rowsRejected":1}`))
	f.Add(uint8(7), "ev-5", []byte(`{"rowsSubmitted":"ten"}`))
	f.Add(uint8(1), "ev-6", []byte(`null`))
	f.Add(uint8(4), "ev-7", []byte(`[]`))
	f.Add(uint8(3), "", []byte(`{}`))
	f.Add(uint8(8), "ev-8", []byte(`not json`))
	f.Fuzz(func(t *testing.T, typeIdx uint8, id string, data []byte) {
		typ := fuzzAnalyticsTypes[int(typeIdx)%len(fuzzAnalyticsTypes)]
		raw := fuzzEnvelope(id, typ, data)
		if raw == nil {
			t.Skip()
		}
		c, proj, processed := fuzzAnalyticsConsumer()
		first := c.HandleMessage(context.Background(), raw)
		fuzzCheckFirstDelivery(t, raw, typ, data, first, proj, processed)
		projected := len(proj.calls)
		second := c.HandleMessage(context.Background(), raw)
		if (first == nil) != (second == nil) {
			t.Fatalf("redelivery changed the outcome: first %v, second %v", first, second)
		}
		if len(proj.calls) != projected {
			t.Fatalf("redelivery of %s projected again: %d -> %d calls", raw, projected, len(proj.calls))
		}
	})
}

// fuzzCheckFirstDelivery judges the first delivery of one message.
func fuzzCheckFirstDelivery(t *testing.T, raw []byte, typ string, data []byte, err error, proj *fakeProjection, processed *fakeProcessed) {
	t.Helper()
	if !fuzzClassifiedOutcome(err) {
		t.Fatalf("HandleMessage(%s) = %v, want nil or a classified poison error", raw, err)
	}
	// The envelope itself is judged by the shared decoder (tested in its own package): an id the
	// CloudEvents rules refuse (empty, blank) makes the whole message a non-CloudEvent.
	_, envelopeErr := cloudevents.Decode(raw)
	if (envelopeErr != nil) != errors.Is(err, cloudevents.ErrNotCloudEvent) {
		t.Fatalf("envelope %s: decoder says %v, HandleMessage says %v", raw, envelopeErr, err)
	}
	projected := len(proj.calls)
	unrelated := typ == fuzzAnalyticsTypes[len(fuzzAnalyticsTypes)-1]
	switch {
	case envelopeErr != nil:
	case unrelated:
		if err != nil || projected != 0 || len(processed.seen) != 0 {
			t.Fatalf("an unrelated type must be acknowledged untouched: err %v, %d call(s), %d id(s) marked", err, projected, len(processed.seen))
		}
		return
	case fuzzReadable(data) != (err == nil):
		t.Fatalf("a %s payload %q readable=%v but HandleMessage = %v", typ, data, fuzzReadable(data), err)
	case err == nil && projected != 1:
		t.Fatalf("a readable %s payload %q was projected %d times, want once", typ, data, projected)
	}
	if err != nil && (projected != 0 || len(processed.seen) != 0) {
		t.Fatalf("failed message %s still projected %d call(s) and marked %d id(s)", raw, projected, len(processed.seen))
	}
}

// FuzzAnalyticsConsumerHandleRawMessage: any bytes on the topic never panic the consumer; the outcome is nil or
// a classified poison error, and nothing is projected unless the bytes are a valid CloudEvent.
func FuzzAnalyticsConsumerHandleRawMessage(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte(`{"specversion":"1.0","id":"1","source":"/s","type":"` + fuzzAnalyticsTypes[0] + `"}`))
	f.Add([]byte(`{"specversion":"0.3","id":"1","source":"/s","type":"` + fuzzAnalyticsTypes[0] + `"}`))
	f.Add([]byte(`{"eventId":"1","eventType":"SiteRegistered","siteCode":"WH1"}`))
	f.Add([]byte{0x00, 0xff, '{'})
	f.Fuzz(func(t *testing.T, raw []byte) {
		c, proj, processed := fuzzAnalyticsConsumer()
		err := c.HandleMessage(context.Background(), raw)
		if !fuzzClassifiedOutcome(err) {
			t.Fatalf("HandleMessage(%q) = %v, want nil or a classified poison error", raw, err)
		}
		if err != nil && (len(proj.calls) != 0 || len(processed.seen) != 0) {
			t.Fatalf("failed message %q still projected or marked processed", raw)
		}
		if len(proj.calls) > 1 {
			t.Fatalf("one message projected %d times", len(proj.calls))
		}
	})
}
