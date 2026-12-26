// Package pgtrace is the otelpgx tracer every pool uses. otelpgx records
// err.Error() on the span, and Postgres and pgx error texts quote row and
// argument values, so errors are redacted before it sees them.
package pgtrace

import (
	"context"
	"errors"
	"fmt"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tracer is otelpgx.Tracer with redacted errors.
type Tracer struct{ *otelpgx.Tracer }

// New builds the tracer.
func New(opts ...otelpgx.Option) Tracer { return Tracer{otelpgx.NewTracer(opts...)} }

// redact keeps what otelpgx classifies on (no rows, SQLSTATE) and drops text.
func redact(err error) error {
	if err == nil || errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return &pgconn.PgError{Severity: pgErr.Severity, Code: pgErr.Code, Message: "redacted"}
	}
	for _, known := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	return fmt.Errorf("redacted %T", err)
}

// TraceQueryEnd implements pgx.QueryTracer.
func (t Tracer) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	data.Err = redact(data.Err)
	t.Tracer.TraceQueryEnd(ctx, conn, data)
}

// TraceCopyFromEnd implements pgx.CopyFromTracer.
func (t Tracer) TraceCopyFromEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceCopyFromEndData) {
	data.Err = redact(data.Err)
	t.Tracer.TraceCopyFromEnd(ctx, conn, data)
}

// TraceBatchQuery implements pgx.BatchTracer.
func (t Tracer) TraceBatchQuery(ctx context.Context, conn *pgx.Conn, data pgx.TraceBatchQueryData) {
	data.Err = redact(data.Err)
	t.Tracer.TraceBatchQuery(ctx, conn, data)
}

// TraceBatchEnd implements pgx.BatchTracer.
func (t Tracer) TraceBatchEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceBatchEndData) {
	data.Err = redact(data.Err)
	t.Tracer.TraceBatchEnd(ctx, conn, data)
}

// TraceConnectEnd implements pgx.ConnectTracer.
func (t Tracer) TraceConnectEnd(ctx context.Context, data pgx.TraceConnectEndData) {
	data.Err = redact(data.Err)
	t.Tracer.TraceConnectEnd(ctx, data)
}

// TracePrepareEnd implements pgx.PrepareTracer.
func (t Tracer) TracePrepareEnd(ctx context.Context, conn *pgx.Conn, data pgx.TracePrepareEndData) {
	data.Err = redact(data.Err)
	t.Tracer.TracePrepareEnd(ctx, conn, data)
}

// TraceAcquireEnd implements pgxpool.AcquireTracer.
func (t Tracer) TraceAcquireEnd(ctx context.Context, pool *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	data.Err = redact(data.Err)
	t.Tracer.TraceAcquireEnd(ctx, pool, data)
}
