package kafkaspan_test

import (
	"context"
	"testing"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/kafkaspan"
)

func TestPublishAndConsumeShareOneTrace(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	_, pub, headers := kafkaspan.Publish(context.Background(), "t", []kafkago.Header{{Key: "content-type", Value: []byte("x")}})
	pub.End()
	_, con := kafkaspan.Consume(context.Background(), kafkago.Message{Topic: "t", Headers: headers})
	kafkaspan.Fail(con, "bad")
	con.End()

	ended := spans.Ended()
	if len(ended) != 2 {
		t.Fatalf("spans = %d, want 2", len(ended))
	}
	p, c := ended[0], ended[1]
	if p.Name() != "kafka.publish t" || p.SpanKind() != trace.SpanKindProducer {
		t.Fatalf("producer span = %s %s", p.Name(), p.SpanKind())
	}
	if c.Name() != "kafka.consume t" || c.SpanKind() != trace.SpanKindConsumer || c.Status().Code != codes.Error {
		t.Fatalf("consumer span = %s %s %v", c.Name(), c.SpanKind(), c.Status())
	}
	if c.Parent().SpanID() != p.SpanContext().SpanID() || c.SpanContext().TraceID() != p.SpanContext().TraceID() {
		t.Fatal("the consumer span is not a child of the producer span")
	}
}
