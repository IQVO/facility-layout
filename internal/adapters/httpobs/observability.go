// Package httpobs is the one HTTP observability chain every server of this
// service installs (ADR-0055). It lives outside inbound/http so cmd/mcp and
// cmd/a2a can use it without importing the REST adapter.
package httpobs

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"
)

// Probe paths. The kubelet hits them every few seconds per pod, so they are
// kept out of traces, RED metrics and request logs.
const (
	healthzPath = "/healthz"
	readyzPath  = "/readyz"
)

// Use installs the fleet's standard chain on r, in this order: RequestID,
// otelchi span, request duration and active-request metrics, request log,
// panic recovery. Call it before registering routes.
func Use(r chi.Router, routes chi.Routes, serviceName string, logger *slog.Logger) {
	metricCfg := otelchimetric.NewBaseConfig(serviceName)
	r.Use(
		middleware.RequestID,
		otelchi.Middleware(serviceName, otelchi.WithChiRoutes(routes),
			otelchi.WithFilter(func(r *http.Request) bool { return !isProbe(r) })),
		skipProbes(otelchimetric.NewServerRequestDuration(metricCfg)),
		skipProbes(otelchimetric.NewServerActiveRequests(metricCfg)),
		skipProbes(RequestLogger(logger)),
		middleware.Recoverer,
	)
}

func isProbe(r *http.Request) bool {
	return r.URL.Path == healthzPath || r.URL.Path == readyzPath
}

// skipProbes applies mw to every request except the probe paths.
func skipProbes(mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		wrapped := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isProbe(r) {
				next.ServeHTTP(w, r)
				return
			}
			wrapped.ServeHTTP(w, r)
		})
	}
}
