package kafka

import (
	"context"
	"fmt"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/facility-layout/internal/adapters/kafka/kafkaspan"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// AnalyticsTopic is the dedicated topic the analytics data product consumes. It
// is separate from the integration topic (Topic) so the OLTP integration
// contract and the analytical read-model stream evolve independently (ADR-0010).
const AnalyticsTopic = "warehouse.facility.analytics"

// AnalyticsPublisher publishes facility-layout domain events onto
// AnalyticsTopic as CloudEvents 1.0 (ADR-0024). The `type` is the same as on
// the integration topic (it names the occurrence); `dataschema`
// urn:warehouse:facility-layout:analytics:<EventName>:v1 names the analytics
// stream's shape (it replaces the retired schema_version field). `data` is
// the event's wire DTO (cloudevents.WireData). It satisfies ports.EventPublisher and
// is a SEPARATE adapter from Publisher: the integration publisher (publisher.go,
// ADR-0009) publishes the same events to warehouse.facility.events and is left
// untouched. The composition root fans out to BOTH so the integration and
// analytics streams stay independent.
//
// Consistent with the ADR-0009 integration publisher, every Send
// injects the W3C trace context of the publishing context into the
// message headers (see trace_headers.go), so the analytics projector
// can link its consume spans to the producer's trace.
type AnalyticsPublisher struct {
	Writer Writer
	NewId  func() string
}

// NewAnalyticsPublisher constructs an AnalyticsPublisher writing to
// AnalyticsTopic on brokers. newId mints the CloudEvents `id` (a UUID).
//
// Balancer is kafkago.Hash, not LeastBytes -- see Publisher.NewPublisher's
// doc comment (publisher.go) for why LeastBytes silently ignores Key for
// partition routing; this writer had the same latent gap (ADR 0021).
func NewAnalyticsPublisher(brokers []string, newId func() string) *AnalyticsPublisher {
	return &AnalyticsPublisher{
		//kafka:fixed-topic-writer AnalyticsPublisher.Send is the only writer of p.Writer and builds Message{Key, Value, Headers} with no Topic; the package's Topic-setting Message (RelaySink.Send) goes through RelaySink.Writer, which NewRelaySink builds with no Topic
		Writer: &kafkago.Writer{
			BatchTimeout:           syncWriterBatchTimeout,
			RequiredAcks:           syncWriterRequiredAcks,
			Addr:                   kafkago.TCP(brokers...),
			Topic:                  AnalyticsTopic,
			Balancer:               &kafkago.Hash{},
			AllowAutoTopicCreation: true,
		},
		NewId: newId,
	}
}

// Encode translates event into its Kafka wire form on AnalyticsTopic,
// without sending it. eventId is supplied by the caller so the outbox can
// persist the same id it will later publish under.
func (p *AnalyticsPublisher) Encode(_ context.Context, event shared.DomainEvent, eventId string) (Encoded, error) {
	return encodeCloudEvent(AnalyticsTopic, cloudevents.StreamAnalytics, event, eventId)
}

// Publish emits event onto AnalyticsTopic as a CloudEvent. The
// message key is the event's aggregate identity (so all events for one
// aggregate land on the same partition, preserving per-aggregate order).
func (p *AnalyticsPublisher) Publish(ctx context.Context, event shared.DomainEvent) error {
	enc, err := p.Encode(ctx, event, p.NewId())
	if err != nil {
		return err
	}
	if err := p.Send(ctx, enc); err != nil {
		return fmt.Errorf("kafka: publish %s analytics event: %w", event.EventName(), err)
	}
	return nil
}

// Send writes one already-encoded message to AnalyticsTopic (the Writer's
// fixed topic; see Publisher.send's doc comment for why enc.Topic is not
// applied here). The W3C trace context of ctx is injected into the
// message headers (ADR-0009).
func (p *AnalyticsPublisher) Send(ctx context.Context, enc Encoded) error {
	ctx, span, headers := kafkaspan.Publish(ctx, AnalyticsTopic, []kafkago.Header{cloudevents.ContentTypeHeader()})
	defer span.End()
	msg := kafkago.Message{Key: enc.Key, Value: enc.Value, Headers: headers}
	err := p.Writer.WriteMessages(ctx, msg)
	if err != nil {
		kafkaspan.Fail(span, "kafka write failed")
	}
	return err
}

// Close releases the underlying Kafka writer.
func (p *AnalyticsPublisher) Close() error {
	if w, ok := p.Writer.(*kafkago.Writer); ok {
		return w.Close()
	}
	return nil
}

// Compile-time assertion that AnalyticsPublisher satisfies the outbound
// event-publishing port.
var _ ports.EventPublisher = (*AnalyticsPublisher)(nil)
