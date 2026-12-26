package kafka

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
)

// secret stands for any payload content: none of it may reach a log, a span
// or the x-dlq-error header.
const secret = "SECRET-VALUE"

func TestFailureDescriptionsNeverQuoteTheMessage(t *testing.T) {
	_, envelopeErr := cloudevents.Decode([]byte(`{"specversion":"1.0","id":"1","source":"/s","type":"t","time":"` + secret + `"}`))
	cases := map[string]error{
		"envelope":   envelopeErr,
		"wrong type": fmt.Errorf("analytics: decode data: %w", dataDecodeError([]byte(`{"siteCode":7,"x":"`+secret+`"}`))),
		"not object": fmt.Errorf("analytics: decode data: %w", dataDecodeError([]byte(`"`+secret+`"`))),
		"syntax":     dataDecodeError([]byte(`{` + secret)),
		"other":      fmt.Errorf("apply: %w", errors.New(secret)),
	}
	for name, err := range cases {
		if err == nil {
			t.Fatalf("%s: no error to describe", name)
		}
		got := describeErr(err)
		if got == "" || strings.Contains(got, secret) {
			t.Errorf("%s: describeErr = %q", name, got)
		}
	}
}

func TestHandleMessageDecodeErrorDoesNotQuoteThePayload(t *testing.T) {
	raw := []byte(`{"specversion":"1.0","id":"1","source":"/s","type":"` + typeSiteRegistered +
		`","time":"2026-10-08T14:00:00Z","datacontenttype":"application/json","data":{"siteCode":["` + secret + `"]}}`)
	c := &AnalyticsConsumer{Processed: neverProcessed{}}
	err := c.HandleMessage(t.Context(), raw)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "siteCode") {
		t.Fatalf("HandleMessage error = %v, want one naming the field without its value", err)
	}
}

type neverProcessed struct{ ProcessedEvents }

func (neverProcessed) IsProcessed(context.Context, string) (bool, error) { return false, nil }
