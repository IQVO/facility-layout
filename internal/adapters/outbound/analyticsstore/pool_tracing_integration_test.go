//go:build integration

package analyticsstore_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/analyticsstore"
)

func TestAnalyticsPoolTracesQueries(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	ctx, parent := otel.Tracer("test").Start(context.Background(), "parent")
	pool, err := analyticsstore.NewPool(ctx, analyticsURL)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("exec: %v", err)
	}
	parent.End()

	for _, s := range spans.Ended() {
		if s.InstrumentationScope().Name == "github.com/exaring/otelpgx" && s.SpanContext().TraceID() == parent.SpanContext().TraceID() {
			return
		}
	}
	t.Fatal("no otelpgx span under the caller's span")
}
