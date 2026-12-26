// Package errdesc describes an error for telemetry (logs, spans, dead-letter
// headers) without the values its text would otherwise quote.
package errdesc

import (
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// sqlStater is implemented by *pgconn.PgError.
type sqlStater interface {
	error
	SQLState() string
}

// Safe returns err's text with every value-quoting cause in its chain
// (Postgres, JSON, time and number parsing, request URL query and userinfo)
// replaced by a description of its kind. The wrapping context is kept.
// It returns "" for a nil error.
func Safe(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	replace := func(cause error, desc string) {
		msg = strings.ReplaceAll(msg, cause.Error(), desc)
	}

	var pgErr sqlStater
	if errors.As(err, &pgErr) {
		replace(pgErr, "postgres error (SQLSTATE "+pgErr.SQLState()+")")
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		replace(syntaxErr, JSON(syntaxErr))
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		replace(typeErr, JSON(typeErr))
	}
	var timeErr *time.ParseError
	if errors.As(err, &timeErr) {
		replace(timeErr, JSON(timeErr))
	}
	var numErr *strconv.NumError
	if errors.As(err, &numErr) {
		replace(numErr, "invalid number: "+numErr.Err.Error())
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		msg = strings.ReplaceAll(msg, strconv.Quote(urlErr.URL), strconv.Quote(bareURL(urlErr.URL)))
	}
	return msg
}

// JSON describes a decode failure by kind and field or offset, never by value.
func JSON(err error) string {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	var timeErr *time.ParseError
	switch {
	case errors.As(err, &syntaxErr):
		return "invalid JSON at offset " + strconv.FormatInt(syntaxErr.Offset, 10)
	case errors.As(err, &typeErr):
		// Value is "string", "number 12.5", ...: keep the kind only.
		kind, _, _ := strings.Cut(typeErr.Value, " ")
		return "JSON field " + strconv.Quote(typeErr.Field) + ": cannot decode " + kind + " into " + typeErr.Type.String()
	case errors.As(err, &timeErr):
		return "invalid timestamp"
	default:
		return "undecodable JSON (" + reflect.TypeOf(err).String() + ")"
	}
}

// bareURL is raw without its query, fragment and userinfo.
func bareURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "redacted"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String()
}
