package httpobs

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestUseTracesAndLogsEverythingButTheProbes(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	var logs bytes.Buffer
	r := chi.NewRouter()
	Use(r, r, "test", slog.New(slog.NewTextHandler(&logs, nil)))
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	r.Get("/healthz", ok)
	r.Get("/readyz", ok)
	r.Get("/things/{id}", ok)

	for _, path := range []string{"/healthz", "/readyz", "/things/7"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	ended := spans.Ended()
	if len(ended) != 1 || !strings.Contains(ended[0].Name(), "/things/{id}") {
		t.Fatalf("spans = %v, want only the /things/{id} span", ended)
	}
	out := logs.String()
	if strings.Contains(out, "healthz") || strings.Contains(out, "readyz") || !strings.Contains(out, "/things/7") {
		t.Fatalf("request log = %q, want only /things/7", out)
	}
}
