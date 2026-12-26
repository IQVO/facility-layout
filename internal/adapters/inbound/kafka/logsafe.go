package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/claudioed/facility-layout/internal/application/errdesc"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
)

// Event-derived values (CloudEvent ids, types, subjects, payload fields, decode
// and use-case errors) are external input: strip CR and LF before they reach a
// log attribute so a crafted event cannot forge a log line.

// sanitizeLog strips CR and LF from s before it is logged.
func sanitizeLog(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
}

// sanitizeErr is sanitizeLog for the text of an error that carries no message
// content, such as a broker lookup ("" for a nil error).
func sanitizeErr(err error) string {
	if err == nil {
		return ""
	}
	return sanitizeLog(errdesc.Safe(err))
}

// safeError is an error whose text is built here and quotes no message content.
type safeError struct{ reason string }

func (e *safeError) Error() string { return e.reason }

// dataDecodeError says why data is not the object the projection reads, by
// field, type and offset only (ADR-0055).
func dataDecodeError(data []byte) error {
	var dst analyticsData
	err := json.Unmarshal(data, &dst)
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &typeErr):
		return &safeError{fmt.Sprintf("field %q is not a %s (offset %d)", typeErr.Field, typeErr.Type, typeErr.Offset)}
	case errors.As(err, &syntaxErr):
		return &safeError{fmt.Sprintf("invalid JSON at offset %d", syntaxErr.Offset)}
	default:
		return &safeError{"data is not the expected JSON object"}
	}
}

// describeErr is what a failed message's log line, span and x-dlq-error header
// say: a class of failure, never the error text, which can quote the payload
// (CloudEvents, JSON, time and PostgreSQL errors all do).
func describeErr(err error) string {
	var safe *safeError
	var sqlErr interface{ SQLState() string }
	var netErr net.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &safe):
		return "decode data: " + safe.reason
	case errors.Is(err, cloudevents.ErrNotCloudEvent):
		return "not a valid CloudEvents 1.0 event"
	case errors.As(err, &sqlErr):
		return "database error (SQLSTATE " + sqlErr.SQLState() + ")"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline exceeded"
	case errors.As(err, &netErr):
		return "network error"
	default:
		return fmt.Sprintf("handler failed (%T)", rootCause(err))
	}
}

// rootCause follows the single-error Unwrap chain to its end.
func rootCause(err error) error {
	for next := errors.Unwrap(err); next != nil; next = errors.Unwrap(err) {
		err = next
	}
	return err
}
