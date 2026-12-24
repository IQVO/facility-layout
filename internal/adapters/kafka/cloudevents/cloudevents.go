// Package cloudevents is this service's single home for the fleet-mandatory
// CloudEvents 1.0 envelope (see the "CloudEvents 1.0 as the mandatory event
// envelope" ADR). Every Kafka publisher and consumer in the service goes
// through New / Decode / ContentTypeHeader — nothing else hand-builds an
// envelope.
//
// REFERENCE IMPLEMENTATION shared across the fleet. Copy into
// internal/adapters/kafka/cloudevents/cloudevents.go and change ONLY the
// four constants marked "per repo".
package cloudevents

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	ce "github.com/cloudevents/sdk-go/v2/event"
	kafkago "github.com/segmentio/kafka-go"
)

const (
	// Per repo.
	Repo      = "facility-layout"
	Subdomain = "wms"
	Context   = "facility-layout" // bounded-context segment of `type`
	Source    = "/warehouse/" + Repo

	SpecVersion     = ce.CloudEventsVersionV1 // "1.0"
	DataContentType = "application/json"
	// MediaType is the Kafka `content-type` header value for structured mode.
	MediaType = "application/cloudevents+json; charset=UTF-8"

	StreamEvents    = "events"
	StreamAnalytics = "analytics"
)

// ErrNotCloudEvent marks a message that is not a valid CloudEvents 1.0 event.
// It is deterministic: consumers DLQ/skip it, never retry it.
var ErrNotCloudEvent = errors.New("cloudevents: message is not a valid CloudEvents 1.0 event")

// Type builds com.warehouse.<subdomain>.<context>.<entity>.<EventName>.
func Type(entity, eventName string) string {
	return fmt.Sprintf("com.warehouse.%s.%s.%s.%s", Subdomain, Context, entity, eventName)
}

// DataSchema builds urn:warehouse:<repo>:<stream>:<EventName>:v<version>.
func DataSchema(stream, eventName string, version int) string {
	return fmt.Sprintf("urn:warehouse:%s:%s:%s:v%d", Repo, stream, eventName, version)
}

// Spec describes one event occurrence to encode.
type Spec struct {
	ID        string    // UUID, minted once per occurrence, stable across outbox redelivery
	Entity    string    // aggregate segment of `type`, e.g. "order"
	EventName string    // PascalCase domain event name, e.g. "OrderAllocated"
	Subject   string    // aggregate instance id
	Time      time.Time // domain occurred-at
	Stream    string    // StreamEvents | StreamAnalytics
	Version   int       // dataschema version, >= 1
	Data      any       // payload, marshalled as JSON
}

// New builds and validates the CloudEvent and returns its structured-mode
// JSON bytes (the Kafka message value).
func New(s Spec) ([]byte, error) {
	if s.Subject == "" {
		return nil, fmt.Errorf("cloudevents: %s: empty subject", s.EventName)
	}
	if s.Version < 1 {
		s.Version = 1
	}
	e := ce.New(SpecVersion)
	e.SetID(s.ID)
	e.SetSource(Source)
	e.SetType(Type(s.Entity, s.EventName))
	e.SetSubject(s.Subject)
	e.SetTime(s.Time.UTC())
	e.SetDataSchema(DataSchema(s.Stream, s.EventName, s.Version))
	if err := e.SetData(DataContentType, s.Data); err != nil {
		return nil, fmt.Errorf("cloudevents: set data: %w", err)
	}
	if err := e.Validate(); err != nil {
		return nil, fmt.Errorf("cloudevents: invalid event: %w", err)
	}
	return json.Marshal(e)
}

// ContentTypeHeader is the Kafka header every produced message carries.
func ContentTypeHeader() kafkago.Header {
	return kafkago.Header{Key: "content-type", Value: []byte(MediaType)}
}

// Decode parses and validates a structured-mode message value. Anything that
// is not a valid CloudEvents 1.0 event (including the retired flat envelope)
// yields an error wrapping ErrNotCloudEvent.
func Decode(value []byte) (ce.Event, error) {
	var e ce.Event
	if err := unmarshalEnvelope(value, &e); err != nil {
		return ce.Event{}, fmt.Errorf("%w: %w", ErrNotCloudEvent, err)
	}
	if e.SpecVersion() != SpecVersion {
		return ce.Event{}, fmt.Errorf("%w: specversion %q", ErrNotCloudEvent, e.SpecVersion())
	}
	if err := e.Validate(); err != nil {
		return ce.Event{}, fmt.Errorf("%w: %w", ErrNotCloudEvent, err)
	}
	return e, nil
}

// unmarshalEnvelope is json.Unmarshal into a CloudEvent that does not depend on the order of the members or on the
// numbers inside `data` (harness-template decision 0003). The SDK's reader parses `data` as a generic value, and on a JSON number outside
// float64 (`1e700`) it fails the whole message, returns without the members that follow `data`, or cuts `data`
// short. A spec-valid event is then rejected, and a consumer that classes the rejection as "not a CloudEvent" drops
// it. When the first decode fails or yields an invalid event and the message has a `data` member, the envelope is
// decoded again WITHOUT `data`, and `data` is attached as the raw bytes it had on the wire. The retry is used only
// if it yields a valid event; otherwise the first outcome is returned unchanged.
func unmarshalEnvelope(value []byte, e *ce.Event) error {
	err := json.Unmarshal(value, e)
	if err == nil && e.Validate() == nil {
		return nil
	}
	rest, data, isBase64, ok := splitData(value)
	if !ok {
		return err
	}
	var retry ce.Event
	if json.Unmarshal(rest, &retry) != nil || attachData(&retry, data, isBase64) != nil || retry.Validate() != nil {
		return err
	}
	*e = retry
	return nil
}

// attachData sets the event's data to the raw bytes it had on the wire (base64 decoded for `data_base64`). A JSON
// `null` means no data, as in the SDK.
func attachData(e *ce.Event, data json.RawMessage, isBase64 bool) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	raw := []byte(data)
	if isBase64 {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		decoded, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return err
		}
		raw = decoded
	}
	contentType := e.DataContentType()
	if contentType == "" {
		contentType = ce.ApplicationJSON
	}
	return e.SetData(contentType, raw)
}

// splitData returns the JSON object without its `data` / `data_base64` member, and that member's raw bytes. No
// number is parsed. It reports false when value is not an object, has neither member, or has both.
func splitData(value []byte) (rest []byte, data json.RawMessage, isBase64 bool, ok bool) {
	var members map[string]json.RawMessage
	if json.Unmarshal(value, &members) != nil {
		return nil, nil, false, false
	}
	plain, hasData := members["data"]
	encoded, hasBase64 := members["data_base64"]
	if hasData == hasBase64 {
		return nil, nil, false, false
	}
	delete(members, "data")
	delete(members, "data_base64")
	rest, err := json.Marshal(members)
	if err != nil {
		return nil, nil, false, false
	}
	if hasBase64 {
		return rest, encoded, true, true
	}
	return rest, plain, false, true
}
