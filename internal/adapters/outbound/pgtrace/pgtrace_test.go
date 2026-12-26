//go:build integration

package pgtrace_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/analyticsstore"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
)

const secret = "s3cr3t-value"

func TestPoolSpansCarryNoErrorText(t *testing.T) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}

	for name, open := range map[string]func(context.Context, string) (*pgxpool.Pool, error){
		"operational": postgres.NewPool,
		"analytics":   analyticsstore.NewPool,
	} {
		t.Run(name, func(t *testing.T) { assertRedacted(t, ctx, url, open) })
	}
}

func assertRedacted(t *testing.T, ctx context.Context, url string, open func(context.Context, string) (*pgxpool.Pool, error)) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	pool, err := open(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	spanCtx, parent := provider.Tracer("test").Start(ctx, "parent")
	failQueries(t, spanCtx, pool)
	parent.End()

	sqlState := false
	for _, span := range recorder.Ended() {
		text := fmt.Sprint(span.Status().Description, span.Attributes(), span.Events())
		if strings.Contains(text, secret) {
			t.Errorf("span %q leaks the value: %s", span.Name(), text)
		}
		sqlState = sqlState || strings.Contains(text, "22P02")
	}
	if !sqlState {
		t.Error("no span kept the SQLSTATE of the failed query")
	}
}

// failQueries runs a server-side cast failure, a client-side argument encoding
// failure and a failing batch, each quoting the secret in its error text.
func failQueries(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, "SELECT CAST($1::text AS int)", secret).Scan(&n); err == nil {
		t.Fatal("expected the cast to fail")
	}
	if _, err := pool.Exec(ctx, "SELECT $1::int", secret); err == nil {
		t.Fatal("expected the argument encoding to fail")
	}
	batch := &pgx.Batch{}
	batch.Queue("SELECT CAST($1::text AS int)", secret)
	if err := pool.SendBatch(ctx, batch).Close(); err == nil {
		t.Fatal("expected the batch to fail")
	}
}
