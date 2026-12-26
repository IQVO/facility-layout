package a2a

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

type leakyDBError struct{}

func (leakyDBError) Error() string    { return `invalid input syntax: "s3cret"` }
func (leakyDBError) SQLState() string { return "22P02" }

func TestUnexpectedSkillErrorLogOmitsDatabaseValues(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	problemFromUseCase(context.Background(), fmt.Errorf("query: %w", leakyDBError{}))

	if got := buf.String(); strings.Contains(got, "s3cret") || !strings.Contains(got, "SQLSTATE 22P02") {
		t.Fatalf("logged %s", got)
	}
}
