package a2a

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// An unexpected failure is logged without the values its text quotes.
func TestUnexpectedErrorLogDoesNotQuoteValues(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	_, cause := time.Parse(time.RFC3339, "s3cr3t-value")
	_ = problemFromUseCase(context.Background(), fmt.Errorf("read site: %w", cause))

	if out := logs.String(); strings.Contains(out, "s3cr3t") || !strings.Contains(out, "read site") {
		t.Fatalf("log = %s", out)
	}
}
