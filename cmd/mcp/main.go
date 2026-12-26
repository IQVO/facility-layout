// Command mcp is the composition root for the Facility Layout MCP server: it
// wires env config to outbound adapters, adapters to the read use cases, and
// those to the inbound MCP adapter, then serves MCP over Streamable HTTP. It
// is a second, independent deployable alongside cmd/facility (the HTTP
// service), per ADR-0007.
//
// facility-layout is a read-only Open Host Service, so this server wires only
// the read use cases (GetSiteLayout, GetZoneGrid, ListSites) and exposes only
// read tools.
//
// There is no authentication layer in front of this server: the fleet's
// static-bearer-key rollout was removed (see the ADR recorded alongside that
// change). It is reachable only from inside the cluster.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/claudioed/facility-layout/internal/application/errdesc"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/facility-layout/internal/adapters/httpobs"
	inboundmcp "github.com/claudioed/facility-layout/internal/adapters/inbound/mcp"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/bootretry"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/telemetry"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
)

func main() {
	if err := run(); err != nil {
		slog.Error("mcp server exited with error", "error", errdesc.Safe(err))
		os.Exit(1)
	}
}

func run() error {
	serviceName := getenv("OTEL_SERVICE_NAME", "facility-layout-mcp")

	logger := telemetry.NewLogger(os.Stdout, getenv("LOG_LEVEL", "info"), serviceName)
	slog.SetDefault(logger)

	// Fail fast, before telemetry, any connection and the listener: the MCP
	// server reads the facility map from real Postgres (ADR 0039).
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errNoDatabase
	}

	// Same non-blocking telemetry setup as the HTTP service: an unreachable
	// Collector degrades to dropped telemetry, never a server that won't start.
	shutdownTelemetry, err := telemetry.Setup(
		context.Background(),
		serviceName,
		getenv("SERVICE_VERSION", "dev"),
		getenv("OTEL_EXPORTER_OTLP_ENDPOINT", telemetry.DefaultOTLPEndpoint),
	)
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownTelemetry(shutdownCtx)
	}()

	httpAddr := getenv("MCP_ADDR", ":8090")
	// See buildAdapters' doc comment and ADR
	// 0023-migrations-direct-postgres-connection.md (mirroring
	// order-management's ADR-0029) for the full "why" (session-scoped
	// pg_advisory_lock vs PgBouncer transaction-pooling incompatibility).
	// This binary also runs migrations on start (buildAdapters below), so
	// it needs the same direct-connection split as cmd/facility.
	migrationsDatabaseURL := getenv("MIGRATIONS_DATABASE_URL", databaseURL)
	migrationsPath := getenv("MIGRATIONS_PATH", "migrations")

	adapters, closeAdapters, err := buildAdapters(databaseURL, migrationsDatabaseURL, migrationsPath, logger)
	if err != nil {
		return err
	}
	defer closeAdapters()

	// The MCP adapter reuses the SAME read use cases the HTTP adapter uses:
	// GetSiteLayout, GetZoneGrid and ListSites, each over the same repos. No
	// write use case is wired — this context's map is consumed, not mutated.
	//
	// When REPORTS_BASE_URL is set, the curated catalog-growth report tool is
	// additionally wired to call the facility-reports REST service (ADR-0010);
	// when it is unset the tool is simply not registered.
	deps := inboundmcp.Deps{
		GetSiteLayout:       &usecases.GetSiteLayout{Sites: adapters.sites, Zones: adapters.zones, Aisles: adapters.aisles, Slots: adapters.slots, Structures: adapters.structures},
		GetZoneGrid:         &usecases.GetZoneGrid{Zones: adapters.zones, Aisles: adapters.aisles, Slots: adapters.slots},
		ListSites:           &usecases.ListSites{Sites: adapters.sites},
		ListLocationsByRole: &usecases.ListLocationsByRole{Sites: adapters.sites, Zones: adapters.zones, Slots: adapters.slots},
		GetZoneTravelGraph: &usecases.GetZoneTravelGraph{
			Zones: adapters.zones, Aisles: adapters.aisles, Slots: adapters.slots, CrossAisles: adapters.crossAisles,
		},
		EstimateTravelDistance: &usecases.EstimateTravelDistance{
			Zones: adapters.zones, Aisles: adapters.aisles, Slots: adapters.slots, CrossAisles: adapters.crossAisles,
		},
	}
	if reportsURL := os.Getenv("REPORTS_BASE_URL"); reportsURL != "" {
		deps.Reports = inboundmcp.NewReportsRESTClient(reportsURL, nil)
		logger.Info("catalog-growth report tool wired", "reports_base_url", reportsURL)
	}
	server := inboundmcp.NewServer(deps)

	handler := newRouter(inboundmcp.Handler(server), serviceName, logger)

	srv := &http.Server{Addr: httpAddr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}

	go func() {
		logger.Info("mcp server listening (Streamable HTTP)", "addr", httpAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("mcp server failed", "error", errdesc.Safe(err))
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// newRouter wraps the MCP handler in the process's HTTP surface:
//
//   - GET /healthz answers 200 {"status":"ok"}, so the Kubernetes
//     liveness/readiness probes can see the process is up.
//   - The MCP Streamable HTTP endpoint is mounted at BOTH "/" and "/mcp":
//     "/" keeps the original root mount working, "/mcp" is the convention
//     warehouse-ops-agent's *_MCP_ENDPOINT values and the docs' examples
//     use.
func newRouter(mcpHandler http.Handler, serviceName string, logger *slog.Logger) http.Handler {
	r := chi.NewRouter()
	httpobs.Use(r, r, serviceName, logger)
	r.Get("/healthz", healthz)
	r.Handle("/", mcpHandler)
	r.Mount("/mcp", mcpHandler)
	return r
}

// healthz is the process-liveness endpoint; it mirrors the shape
// cmd/facility-projector and cmd/facility-reports already expose.
func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// adapterSet is the read-side outbound repos the MCP server needs: the same
// Postgres repos cmd/facility writes, so both binaries read the same map.
// There is no in-memory variant in the binary (ADR 0039).
type adapterSet struct {
	sites       ports.SiteRepo
	zones       ports.ZoneRepo
	aisles      ports.AisleRepo
	slots       ports.SlotRepo
	structures  ports.FixedStructureRepo
	crossAisles ports.CrossAisleRepo
}

// errNoDatabase is the boot error of a missing DATABASE_URL: this binary reads
// the facility map from real Postgres and has no other runtime.
var errNoDatabase = errors.New("DATABASE_URL is required: this context runs on real Postgres")

// buildAdapters wires the Postgres repos over databaseURL. An empty
// databaseURL is a boot error: there is no fallback runtime.
//
// migrationsDatabaseURL is used ONLY for the golang-migrate step below —
// the pgxpool opened just after it (and used for every subsequent request)
// always uses databaseURL. See cmd/facility/main.go's publisherConfig.
// migrationsDatabaseURL doc comment and ADR
// 0023-migrations-direct-postgres-connection.md for the full "why" a
// direct, non-pooled connection is needed here even though the pgxpool
// opened just after stays on PgBouncer.
func buildAdapters(databaseURL, migrationsDatabaseURL, migrationsPath string, logger *slog.Logger) (adapterSet, func(), error) {
	noop := func() {}

	if databaseURL == "" {
		return adapterSet{}, noop, errNoDatabase
	}

	// Retried, because in this fleet EVERY injected pod's first outbound TCP
	// dial is reset ~10s after the app starts (Istio native sidecars). A
	// single attempt turns that known, transient condition into
	// CrashLoopBackOff; the retry still refuses to boot once the budget is
	// exhausted, reporting the real underlying error.
	if err := bootretry.Retry(context.Background(), logger, "run migrations", func() error {
		return postgres.RunMigrations(migrationsDatabaseURL, migrationsPath)
	}); err != nil {
		return adapterSet{}, noop, err
	}

	pool, err := postgres.NewPool(context.Background(), databaseURL)
	if err != nil {
		return adapterSet{}, noop, err
	}
	// pgxpool does not itself dial until first use, so without this the
	// first real failure would surface inside a request instead of at boot.
	if err := bootretry.Retry(context.Background(), logger, "ping database", func() error {
		return pool.Ping(context.Background())
	}); err != nil {
		pool.Close()
		return adapterSet{}, noop, err
	}

	return adapterSet{
		sites:       postgres.NewSiteRepo(pool),
		zones:       postgres.NewZoneRepo(pool),
		aisles:      postgres.NewAisleRepo(pool),
		slots:       postgres.NewSlotRepo(pool),
		structures:  postgres.NewFixedStructureRepo(pool),
		crossAisles: postgres.NewCrossAisleRepo(pool),
	}, pool.Close, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
