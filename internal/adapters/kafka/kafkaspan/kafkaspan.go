// Package kafkaspan holds the producer and consumer spans of this service's
// Kafka traffic (ADR-0055). It is shared by the inbound consumer (which also
// publishes dead letters) and the outbound publishers.
package kafkaspan

import (
	"context"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/claudioed/facility-layout/internal/adapters/kafka/kafkaspan"

// Publish starts the "kafka.publish <topic>" producer span as a child of ctx
// and returns headers carrying its context (replacing any traceparent already
// there). Without a tracer provider the headers keep what ctx carries.
func Publish(ctx context.Context, topic string, headers []kafkago.Header) (context.Context, trace.Span, []kafkago.Header) {
	ctx, span := start(ctx, "publish", topic, "send", trace.SpanKindProducer)
	out := append([]kafkago.Header(nil), headers...)
	otel.GetTextMapPropagator().Inject(ctx, carrier{&out})
	return ctx, span, out
}

// Stored returns ctx re-parented on the trace context in headers, dropping
// whatever span ctx itself carries: an outbox relay runs outside the request
// that wrote the row.
func Stored(ctx context.Context, headers []kafkago.Header) context.Context {
	ctx = trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	return Extract(ctx, headers)
}

// Extract returns ctx carrying the remote trace context found in headers.
func Extract(ctx context.Context, headers []kafkago.Header) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, carrier{&headers})
}

// Consume starts the "kafka.consume <topic>" consumer span for msg, parented
// to the producer context in its headers.
func Consume(ctx context.Context, msg kafkago.Message) (context.Context, trace.Span) {
	return start(Extract(ctx, msg.Headers), "consume", msg.Topic, "process", trace.SpanKindConsumer)
}

// Fail marks span as failed with reason. Callers pass a description that does
// not quote message content.
func Fail(span trace.Span, reason string) {
	span.SetStatus(codes.Error, reason)
}

func start(ctx context.Context, verb, topic, operation string, kind trace.SpanKind) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "kafka."+verb+" "+topic,
		trace.WithSpanKind(kind),
		trace.WithAttributes(
			semconv.MessagingSystemKafka,
			semconv.MessagingDestinationName(topic),
			semconv.MessagingOperationName(operation),
		),
	)
}

// carrier adapts Kafka headers to the propagator.
type carrier struct{ headers *[]kafkago.Header }

func (c carrier) Get(key string) string {
	for _, h := range *c.headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func (c carrier) Set(key, value string) {
	for i, h := range *c.headers {
		if h.Key == key {
			(*c.headers)[i].Value = []byte(value)
			return
		}
	}
	*c.headers = append(*c.headers, kafkago.Header{Key: key, Value: []byte(value)})
}

func (c carrier) Keys() []string {
	keys := make([]string, 0, len(*c.headers))
	for _, h := range *c.headers {
		keys = append(keys, h.Key)
	}
	return keys
}
