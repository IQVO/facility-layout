package kafka

import (
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// The relay's producer span belongs to the trace stored with the row, never
// to the relay's own context (ADR-0055).
func TestRelaySinkProducerSpanFollowsTheStoredContext(t *testing.T) {
	f := newTraceHeadersFixture(t)
	spans := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	stored := TraceHeaders(f.spanCtx(t))
	relayCtx := f.spanCtx(t)
	w := &traceRecordingWriter{}
	sink := &RelaySink{Writer: w}
	for _, headers := range [][]string{{"stored"}, {}} {
		enc := Encoded{Topic: "t", EventType: "e", Key: []byte("k"), Value: []byte("v")}
		if len(headers) > 0 {
			enc.Headers = stored
		}
		if err := sink.Send(relayCtx, enc); err != nil {
			t.Fatalf("send: %v", err)
		}
	}

	ended := spans.Ended()
	if len(ended) != 2 || ended[0].Name() != "kafka.publish t" {
		t.Fatalf("spans = %v, want two kafka.publish spans", ended)
	}
	storedTrace := headerValue(stored, "traceparent")[3:35]
	if got := ended[0].SpanContext().TraceID().String(); got != storedTrace {
		t.Fatalf("producer trace = %s, want the stored %s", got, storedTrace)
	}
	if ended[1].Parent().IsValid() {
		t.Fatal("a row with no stored context must start its own trace")
	}
	for i, msg := range w.msgs {
		if got := headerValue(msg.Headers, "traceparent")[36:52]; got != ended[i].SpanContext().SpanID().String() {
			t.Fatalf("message %d traceparent does not name its producer span", i)
		}
	}
}
