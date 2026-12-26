package mcp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace/noop"

	inboundmcp "github.com/claudioed/facility-layout/internal/adapters/inbound/mcp"
)

func TestReportsRESTClientPropagatesTheTrace(t *testing.T) {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	var traceparent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceparent = r.Header.Get("traceparent")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	if _, err := inboundmcp.NewReportsRESTClient(srv.URL, nil).GetFreshness(context.Background()); err != nil {
		t.Fatalf("GetFreshness: %v", err)
	}
	if traceparent == "" {
		t.Fatal("the reports call carried no traceparent")
	}
}
