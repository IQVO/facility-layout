package errdesc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type quotingSQLError struct{}

func (quotingSQLError) Error() string    { return `invalid input syntax: "s3cret"` }
func (quotingSQLError) SQLState() string { return "22P02" }

func TestSafeNeverQuotesValues(t *testing.T) {
	var n struct{ A int }
	_, timeErr := time.Parse(time.RFC3339, "s3cret")
	_, numErr := strconv.Atoi("s3cret")
	cases := map[string]error{
		"postgres":    quotingSQLError{},
		"json syntax": json.Unmarshal([]byte(`{"a":s3cret}`), &n),
		"json type":   json.Unmarshal([]byte(`{"a":987654.5}`), &n),
		"time":        timeErr,
		"number":      numErr,
		"url":         &url.Error{Op: "Get", URL: "http://s3cret@host/x?email=s3cret", Err: errors.New("refused")},
	}
	for name, cause := range cases {
		got := Safe(fmt.Errorf("ctx: %w", cause))
		if strings.Contains(got, "s3cret") || strings.Contains(got, "987654") {
			t.Errorf("%s: value leaked: %s", name, got)
		}
		if !strings.HasPrefix(got, "ctx: ") {
			t.Errorf("%s: context lost: %s", name, got)
		}
	}
	if Safe(nil) != "" || Safe(errors.New("plain")) != "plain" {
		t.Error("nil and plain errors must pass through")
	}
}
