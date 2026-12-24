//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/claudioed/facility-layout/internal/adapters/outbound/postgres"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

const legacyIndex = "idx_location_slots_legacy_out_of_service"

// TestMigration0017_AddsThePartialLegacyIndexAndDropsItOnDown: 0017 adds
// the partial index on code over the rows the boot backfill lists
// (status UnderMaintenance, no period), the down migration drops it, and
// up applies again.
func TestMigration0017_AddsThePartialLegacyIndexAndDropsItOnDown(t *testing.T) {
	url, m := migratedTo(t, 16)
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if def := legacyIndexDef(t, ctx, pool); def != "" {
		t.Fatalf("the index exists before 0017: %s", def)
	}

	if err := m.Migrate(17); err != nil {
		t.Fatalf("migrate to 17: %v", err)
	}
	assertVersion(t, ctx, pool, 17, false)
	def := legacyIndexDef(t, ctx, pool)
	for _, want := range []string{"ON public.location_slots USING btree (code)", "status = 'UnderMaintenance'", "out_of_service_reason IS NULL"} {
		if !strings.Contains(def, want) {
			t.Fatalf("index definition %q lacks %q", def, want)
		}
	}

	if err := m.Migrate(16); err != nil {
		t.Fatalf("migrate down to 16: %v", err)
	}
	if def := legacyIndexDef(t, ctx, pool); def != "" {
		t.Fatalf("the down migration left the index: %s", def)
	}
	if err := m.Migrate(17); err != nil {
		t.Fatalf("re-migrate to 17: %v", err)
	}
	if legacyIndexDef(t, ctx, pool) == "" {
		t.Fatal("the index is missing after the re-upgrade")
	}
}

func legacyIndexDef(t *testing.T, ctx context.Context, pool *pgxPool) string {
	t.Helper()
	var def string
	err := pool.QueryRow(ctx, `SELECT coalesce(max(indexdef), '') FROM pg_indexes WHERE indexname = $1`, legacyIndex).Scan(&def)
	if err != nil {
		t.Fatalf("pg_indexes: %v", err)
	}
	return def
}

// TestListLegacyOutOfService_UsesThePartialIndex runs EXPLAIN on the exact
// query the repository sends, over 5000 in-service slots and a few legacy
// ones, after ANALYZE: the plan reads the partial index and never scans the
// table.
func TestListLegacyOutOfService_UsesThePartialIndex(t *testing.T) {
	f := newOOSFixture(t)
	seedLegacySlots(t, f, shared.UnderMaintenance, "WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-01-B")
	// The pool's statement_timeout is for requests, not for a bulk seed on a
	// busy CI runner: lift it inside the seeding transaction only.
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{`SET LOCAL statement_timeout = 0`, `
		INSERT INTO location_slots
		SELECT (jsonb_populate_record(NULL::location_slots, to_jsonb(s) || jsonb_build_object('code', s.code || '-' || g))).*
		FROM location_slots s, generate_series(1, 5000) g WHERE s.code = '` + f.code.String() + `'`, `ANALYZE location_slots`} {
		if _, err := tx.Exec(f.ctx, stmt); err != nil {
			_ = tx.Rollback(f.ctx)
			t.Fatalf("seed in-service slots: %v", err)
		}
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err = f.pool.QueryRow(f.ctx, `EXPLAIN (FORMAT JSON) `+postgres.ListLegacyOutOfServiceSQL, "", 500).Scan(&plan); err != nil {
		t.Fatalf("explain: %v", err)
	}
	if !strings.Contains(plan, legacyIndex) || strings.Contains(plan, `"Seq Scan"`) {
		t.Fatalf("the legacy query does not read %s: %s", legacyIndex, plan)
	}
	t.Logf("plan: %s", plan)
}
