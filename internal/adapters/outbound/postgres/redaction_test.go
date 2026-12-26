package postgres

import (
	"fmt"
	"strings"
	"testing"
)

type quotingDBError struct{}

func (quotingDBError) Error() string    { return `invalid input syntax: "s3cret"` }
func (quotingDBError) SQLState() string { return "22P02" }

// The outbox relay and the sweeper log their errors through sanitizeErr.
func TestLoggedErrorsOmitDatabaseValues(t *testing.T) {
	got := sanitizeErr(fmt.Errorf("pass: %w", quotingDBError{}))
	if strings.Contains(got, "s3cret") || !strings.Contains(got, "SQLSTATE 22P02") {
		t.Fatalf("logged %q", got)
	}
}
