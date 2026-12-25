package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// One span per tool call, refused ones included, with a bounded name and no
// argument text in the status (ADR-0055).
func TestEveryToolCallHasOneBoundedSpan(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := NewServer(newHarness(t).deps).Connect(ctx, serverSide, nil); err != nil {
		t.Fatalf("connect server: %v", err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	const secret = "SECRET-VALUE"
	calls := []*mcp.CallToolParams{
		{Name: "list_sites"},
		{Name: "get_site_layout", Arguments: map[string]any{"siteCode": secret}},
		{Name: "get_site_layout", Arguments: map[string]any{"siteCode": 7}},
		{Name: secret},
	}
	for _, call := range calls {
		_, _ = session.CallTool(ctx, call)
	}

	ended := spans.Ended()
	want := []string{"mcp.tool list_sites", "mcp.tool get_site_layout", "mcp.tool get_site_layout", "mcp.tool unknown"}
	if len(ended) != len(want) {
		t.Fatalf("spans = %d, want %d", len(ended), len(want))
	}
	for i, span := range ended {
		if span.Name() != want[i] {
			t.Errorf("span %d = %q, want %q", i, span.Name(), want[i])
		}
		if strings.Contains(span.Status().Description, secret) {
			t.Errorf("span %d status quotes the arguments: %q", i, span.Status().Description)
		}
		if failed := span.Status().Code == codes.Error; failed != (i > 0) {
			t.Errorf("span %d error status = %v", i, failed)
		}
	}
}
