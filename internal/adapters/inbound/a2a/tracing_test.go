package a2a

import (
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// The skill id and the problem detail are client-influenced: neither may
// reach the span name or status (ADR-0055).
func TestSkillSpansAreBounded(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	const secret = "SECRET-VALUE"
	w := newWire(t, newHarness(t).deps)
	w.skill(t, secret, nil)
	w.skill(t, skillSiteLayout, map[string]any{secret: 1})

	ended := spans.Ended()
	var skills []sdktrace.ReadOnlySpan
	for _, s := range ended {
		if strings.HasPrefix(s.Name(), "a2a.skill ") {
			skills = append(skills, s)
		}
	}
	if len(skills) != 2 {
		t.Fatalf("skill spans = %d, want 2", len(skills))
	}
	for i, want := range []string{"a2a.skill unknown", "a2a.skill " + skillSiteLayout} {
		if skills[i].Name() != want || strings.Contains(skills[i].Status().Description, secret) {
			t.Errorf("span %d = %q status %q", i, skills[i].Name(), skills[i].Status().Description)
		}
	}
}
