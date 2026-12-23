package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// AisleRepo is a pgxpool-backed implementation of ports.AisleRepo.
type AisleRepo struct {
	pool *pgxpool.Pool
}

// NewAisleRepo builds an AisleRepo over pool.
func NewAisleRepo(pool *pgxpool.Pool) *AisleRepo {
	return &AisleRepo{pool: pool}
}

const aisleColumns = `zone_id, aisle_code, sequence_hint, direction, status,
	centreline_start_x_m, centreline_start_y_m, centreline_start_z_m,
	centreline_end_x_m, centreline_end_y_m, centreline_end_z_m,
	access_class, level_access`

// Create inserts a NEW aisle and refuses to create over an existing one
// (ADR-0047): ON CONFLICT DO NOTHING affects 0 rows exactly when the id —
// or the UNIQUE (zone_id, aisle_code) pair, which derives the same id — is
// already held, answering ports.ErrNaturalKeyTaken so the registration use
// case can refuse with duplicate-aisle. The INSERT arm waits on a
// concurrent uncommitted registration of the same aisle, so one of the two
// concurrent creations always loses here. Save remains the update path
// (SetAisleGeometry).
func (r *AisleRepo) Create(ctx context.Context, a *aisle.Aisle) error {
	centreline := a.Centreline()
	accessClass, levelAccess, err := accessProfileColumns(a.AccessProfile())
	if err != nil {
		return err
	}
	tag, err := querierFrom(ctx, r.pool).Exec(ctx, `
		INSERT INTO aisles (
			id, zone_id, aisle_code, sequence_hint, direction, status,
			centreline_start_x_m, centreline_start_y_m, centreline_start_z_m,
			centreline_end_x_m, centreline_end_y_m, centreline_end_z_m,
			access_class, level_access
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (id) DO NOTHING
	`, a.ID(), a.ZoneID(), a.AisleCode(), a.SequenceHint(), string(a.Direction()), string(a.Status()),
		nullableSegmentStartX(centreline), nullableSegmentStartY(centreline), nullableSegmentStartZ(centreline),
		nullableSegmentEndX(centreline), nullableSegmentEndY(centreline), nullableSegmentEndZ(centreline),
		accessClass, levelAccess)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrNaturalKeyTaken
	}
	return nil
}

// Save upserts the aisle. Like the zone's traffic mode, the access profile
// (ADR-0054) is a full-state column pair written by the same unguarded upsert
// as every other aisle column: aisles carry no version, so two writers that
// loaded the same row resolve last-writer-wins, and a declaration is the whole
// profile, never a merge.
func (r *AisleRepo) Save(ctx context.Context, a *aisle.Aisle) error {
	centreline := a.Centreline()
	accessClass, levelAccess, err := accessProfileColumns(a.AccessProfile())
	if err != nil {
		return err
	}
	_, err = querierFrom(ctx, r.pool).Exec(ctx, `
		INSERT INTO aisles (
			id, zone_id, aisle_code, sequence_hint, direction, status,
			centreline_start_x_m, centreline_start_y_m, centreline_start_z_m,
			centreline_end_x_m, centreline_end_y_m, centreline_end_z_m,
			access_class, level_access
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (id) DO UPDATE SET
			sequence_hint = EXCLUDED.sequence_hint,
			direction = EXCLUDED.direction,
			status = EXCLUDED.status,
			centreline_start_x_m = EXCLUDED.centreline_start_x_m,
			centreline_start_y_m = EXCLUDED.centreline_start_y_m,
			centreline_start_z_m = EXCLUDED.centreline_start_z_m,
			centreline_end_x_m = EXCLUDED.centreline_end_x_m,
			centreline_end_y_m = EXCLUDED.centreline_end_y_m,
			centreline_end_z_m = EXCLUDED.centreline_end_z_m,
			access_class = EXCLUDED.access_class,
			level_access = EXCLUDED.level_access
	`, a.ID(), a.ZoneID(), a.AisleCode(), a.SequenceHint(), string(a.Direction()), string(a.Status()),
		nullableSegmentStartX(centreline), nullableSegmentStartY(centreline), nullableSegmentStartZ(centreline),
		nullableSegmentEndX(centreline), nullableSegmentEndY(centreline), nullableSegmentEndZ(centreline),
		accessClass, levelAccess)
	return err
}

// FindByID returns the aisle, or (nil, nil) when it does not exist.
func (r *AisleRepo) FindByID(ctx context.Context, id string) (*aisle.Aisle, error) {
	row := querierFrom(ctx, r.pool).QueryRow(ctx, `SELECT `+aisleColumns+` FROM aisles WHERE id = $1`, id)
	a, err := scanAisle(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// ListByZone returns every aisle in a zone, in walk order.
func (r *AisleRepo) ListByZone(ctx context.Context, zoneID string) ([]*aisle.Aisle, error) {
	rows, err := querierFrom(ctx, r.pool).Query(ctx, `SELECT `+aisleColumns+`
		FROM aisles WHERE zone_id = $1 ORDER BY sequence_hint, aisle_code`, zoneID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*aisle.Aisle, 0)
	for rows.Next() {
		a, err := scanAisle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func scanAisle(row scanner) (*aisle.Aisle, error) {
	var zoneID, aisleCode, direction, status string
	var sequenceHint int
	var startXM, startYM, startZM, endXM, endYM, endZM *float64
	var accessClass *string
	var levelAccess []byte

	if err := row.Scan(&zoneID, &aisleCode, &sequenceHint, &direction, &status,
		&startXM, &startYM, &startZM, &endXM, &endYM, &endZM, &accessClass, &levelAccess); err != nil {
		return nil, err
	}

	dir, err := shared.ParseDirection(direction)
	if err != nil {
		return nil, err
	}
	st, err := shared.ParseStatus(status)
	if err != nil {
		return nil, err
	}
	centreline, err := segmentFromColumns(startXM, startYM, startZM, endXM, endYM, endZM)
	if err != nil {
		return nil, err
	}
	profile, err := accessProfileFromColumns(accessClass, levelAccess)
	if err != nil {
		return nil, err
	}
	return aisle.RehydrateAisle(zoneID, aisleCode, sequenceHint, dir, st, centreline).WithPersistedAccessProfile(profile), nil
}

// accessProfileColumns maps a profile to its two nullable columns (ADR-0054):
// NULL for an empty default and NULL for an empty level map, never an empty
// object, so a never-declared aisle and a cleared one are the same row.
func accessProfileColumns(p aisle.AccessProfile) (accessClass *string, levelAccess []byte, err error) {
	if p.Default != "" {
		c := string(p.Default)
		accessClass = &c
	}
	if len(p.Levels) > 0 {
		// encoding/json writes map keys sorted, so the stored text is stable.
		if levelAccess, err = json.Marshal(p.Levels); err != nil {
			return nil, nil, fmt.Errorf("encode level access: %w", err)
		}
	}
	return accessClass, levelAccess, nil
}

// accessProfileFromColumns rebuilds a profile from its columns. Absent
// columns are the zero profile (every row written before migration 0018).
// A stored profile the domain would not have accepted — an unknown class, a
// level key outside [A-Z0-9]+, more than the allowed entries — is a corrupt
// row and is refused rather than read as something else.
func accessProfileFromColumns(accessClass *string, levelAccess []byte) (aisle.AccessProfile, error) {
	var p aisle.AccessProfile
	if accessClass != nil {
		p.Default = shared.AccessClass(*accessClass)
	}
	if levelAccess != nil {
		if err := json.Unmarshal(levelAccess, &p.Levels); err != nil {
			return aisle.AccessProfile{}, fmt.Errorf("decode level access: %w", err)
		}
	}
	if err := p.Validate(); err != nil {
		return aisle.AccessProfile{}, fmt.Errorf("stored access profile: %w", err)
	}
	return p, nil
}

// nullableSegmentStartX/Y/Z and nullableSegmentEndX/Y/Z return centreline's
// respective endpoint coordinate as a pointer, or nil when no centreline
// has ever been set (ADR-0017) — the all-or-nothing shape the
// 0003_geometry check constraint enforces.
func nullableSegmentStartX(centreline shared.Segment) *float64 {
	if centreline.IsZero() {
		return nil
	}
	v := centreline.Start().XM()
	return &v
}

func nullableSegmentStartY(centreline shared.Segment) *float64 {
	if centreline.IsZero() {
		return nil
	}
	v := centreline.Start().YM()
	return &v
}

func nullableSegmentStartZ(centreline shared.Segment) *float64 {
	if centreline.IsZero() {
		return nil
	}
	v := centreline.Start().ZM()
	return &v
}

func nullableSegmentEndX(centreline shared.Segment) *float64 {
	if centreline.IsZero() {
		return nil
	}
	v := centreline.End().XM()
	return &v
}

func nullableSegmentEndY(centreline shared.Segment) *float64 {
	if centreline.IsZero() {
		return nil
	}
	v := centreline.End().YM()
	return &v
}

func nullableSegmentEndZ(centreline shared.Segment) *float64 {
	if centreline.IsZero() {
		return nil
	}
	v := centreline.End().ZM()
	return &v
}

// segmentFromColumns rebuilds an aisle's centreline Segment from the
// possibly-all-NULL stored columns. The 0003_geometry check constraint
// guarantees the six columns are either all NULL or all set, so seeing
// startXM non-nil is sufficient to know the rest are too.
func segmentFromColumns(startXM, startYM, startZM, endXM, endYM, endZM *float64) (shared.Segment, error) {
	if startXM == nil {
		return shared.Segment{}, nil
	}
	start, err := shared.NewPoint3D(*startXM, *startYM, *startZM)
	if err != nil {
		return shared.Segment{}, err
	}
	end, err := shared.NewPoint3D(*endXM, *endYM, *endZM)
	if err != nil {
		return shared.Segment{}, err
	}
	return shared.NewSegment(start, end)
}
