package http

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type leakyDBError struct{}

func (leakyDBError) Error() string    { return `invalid input syntax: "s3cret"` }
func (leakyDBError) SQLState() string { return "22P02" }

func TestReadinessLogOmitsDatabaseValues(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	g := &Readiness{deps: []Dependency{{Name: "postgres", Check: func(context.Context) error { return fmt.Errorf("query: %w", leakyDBError{}) }}}, timeout: time.Second, now: time.Now}
	g.Failing(context.Background())

	if got := buf.String(); strings.Contains(got, "s3cret") || !strings.Contains(got, "SQLSTATE 22P02") {
		t.Fatalf("logged %s", got)
	}
}
