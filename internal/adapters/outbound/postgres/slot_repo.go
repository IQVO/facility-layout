package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// SlotRepo is a pgxpool-backed implementation of ports.SlotRepo. The
// LocationCode's seven segments are stored as real columns alongside the
// canonical string form, so the zone-grid read model can be answered with
// an indexed query rather than by parsing codes at read time.
type SlotRepo struct {
	pool *pgxpool.Pool
}

// NewSlotRepo builds a SlotRepo over pool.
func NewSlotRepo(pool *pgxpool.Pool) *SlotRepo {
	return &SlotRepo{pool: pool}
}

const slotColumns = `code, site_segment, area_segment, zone_segment, aisle_segment,
	bay_segment, level_segment, position_segment, location_type, role, dock_flow, activities,
	max_weight_kg, max_volume_m3, status, x_m, y_m, z_m, width_m, depth_m, height_m, pick_sequence, version, handling_unit, gln, spot_kind,
	out_of_service_reason, out_of_service_since, out_of_service_expected_back_at`

// Save upserts the slot, version-guarded against a concurrent writer
// (ADR-0025, optimistic concurrency): on an existing row it only applies
// when the row's current version still matches s.Version(), and always
// advances the row by exactly one version. ports.ErrConcurrentModification
// is returned when the row exists but its version no longer matches — the
// caller must re-fetch and re-apply its change, not blindly re-Save the
// same in-memory aggregate.
//
// A version-0 aggregate is a CREATION (ADR-0047): the INSERT arm writes
// the first stored row at version 1, and the guarded ON CONFLICT arm can
// never match a never-persisted aggregate against a stored row (>= 1), so
// a creation that finds the code taken affects 0 rows and answers
// ports.ErrNaturalKeyTaken instead of overwriting the winner's row.
func (r *SlotRepo) Save(ctx context.Context, s *slot.LocationSlot) error {
	code := s.Code()
	functional := s.Functional()
	position := s.Position()
	dimensions := s.Dimensions()
	period := periodColumns(s)
	tag, err := querierFrom(ctx, r.pool).Exec(ctx, `
		INSERT INTO location_slots (
			code, site_segment, area_segment, zone_segment, aisle_segment,
			bay_segment, level_segment, position_segment,
			zone_id, aisle_id, location_type, role, dock_flow, activities,
			max_weight_kg, max_volume_m3, status,
			x_m, y_m, z_m, width_m, depth_m, height_m, pick_sequence, version, handling_unit, gln, spot_kind,
			out_of_service_reason, out_of_service_since, out_of_service_expected_back_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, 1, $26, $27, $28, $29, $30, $31)
		ON CONFLICT (code) DO UPDATE SET
			location_type = EXCLUDED.location_type,
			role = EXCLUDED.role,
			dock_flow = EXCLUDED.dock_flow,
			activities = EXCLUDED.activities,
			max_weight_kg = EXCLUDED.max_weight_kg,
			max_volume_m3 = EXCLUDED.max_volume_m3,
			status = EXCLUDED.status,
			x_m = EXCLUDED.x_m,
			y_m = EXCLUDED.y_m,
			z_m = EXCLUDED.z_m,
			width_m = EXCLUDED.width_m,
			depth_m = EXCLUDED.depth_m,
			height_m = EXCLUDED.height_m,
			pick_sequence = EXCLUDED.pick_sequence,
			handling_unit = EXCLUDED.handling_unit,
			out_of_service_reason = EXCLUDED.out_of_service_reason,
			out_of_service_since = EXCLUDED.out_of_service_since,
			out_of_service_expected_back_at = EXCLUDED.out_of_service_expected_back_at,
			version = location_slots.version + 1
		WHERE location_slots.version = $25
	`,
		code.String(), code.Site(), code.Area(), code.Zone(), code.Aisle(),
		code.Bay(), code.Level(), code.Position(),
		code.ZoneID(), code.AisleID(), s.LocationType(), string(s.Role()),
		nullableDockFlow(functional), activityColumn(functional),
		nullableFloat(s.Capacity()), nullableVolume(s.Capacity()), string(s.Status()),
		nullablePositionX(position), nullablePositionY(position), nullablePositionZ(position),
		nullableDimensionWidth(dimensions), nullableDimensionDepth(dimensions), nullableDimensionHeight(dimensions),
		s.PickSequence(), s.Version(), nullableHandlingUnit(s.HandlingUnit()), nullableGLN(s.GLN()), nullableSpotKind(s.SpotKind()),
		period.reason, period.since, period.expectedBackAt)
	if err != nil {
		if isUniqueViolation(err, automatedStoragePerAisleIndex) {
			return ports.ErrAutomatedStorageAisleTaken
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		if s.Version() == 0 {
			// A never-persisted aggregate found its code taken (ADR-0047):
			// the guarded arm above cannot match a stored row, so 0 rows
			// means another writer's creation won.
			return ports.ErrNaturalKeyTaken
		}
		// The row exists (this is the ON CONFLICT arm; a plain INSERT into
		// an empty slot always affects exactly 1 row) but its version no
		// longer matches what s was loaded at.
		return ports.ErrConcurrentModification
	}
	return nil
}

// FindByCode returns the slot, or (nil, nil) when it does not exist.
func (r *SlotRepo) FindByCode(ctx context.Context, code shared.LocationCode) (*slot.LocationSlot, error) {
	row := querierFrom(ctx, r.pool).QueryRow(ctx, `SELECT `+slotColumns+` FROM location_slots WHERE code = $1`, code.String())

	s, err := scanSlot(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// ListByAisle returns every slot in an aisle, ordered bay -> level -> position.
func (r *SlotRepo) ListByAisle(ctx context.Context, aisleID string) ([]*slot.LocationSlot, error) {
	return r.list(ctx, `SELECT `+slotColumns+` FROM location_slots WHERE aisle_id = $1
		ORDER BY bay_segment, level_segment, position_segment`, aisleID)
}

// ListByZone returns every slot in a zone, ordered aisle -> bay -> level -> position.
func (r *SlotRepo) ListByZone(ctx context.Context, zoneID string) ([]*slot.LocationSlot, error) {
	return r.list(ctx, `SELECT `+slotColumns+` FROM location_slots WHERE zone_id = $1
		ORDER BY aisle_segment, bay_segment, level_segment, position_segment`, zoneID)
}

func (r *SlotRepo) list(ctx context.Context, query, arg string) ([]*slot.LocationSlot, error) {
	rows, err := querierFrom(ctx, r.pool).Query(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*slot.LocationSlot, 0)
	for rows.Next() {
		s, err := scanSlot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// scanner is the shared shape of pgx.Row and pgx.Rows; every repo in
// this package types its scan helper with it.
type scanner interface {
	Scan(dest ...any) error
}

// nullableSpotKind maps the optional yard spot kind to its nullable column:
// NULL when none was ever recorded (ADR-0045).
func nullableSpotKind(kind shared.SpotKind) *string {
	if kind == "" {
		return nil
	}
	v := string(kind)
	return &v
}

// nullableHandlingUnit maps the optional handling unit to its nullable column:
// NULL when none was ever recorded (ADR-0040).
func nullableHandlingUnit(unit shared.HandlingUnit) *string {
	if unit == "" {
		return nil
	}
	v := string(unit)
	return &v
}

func scanSlot(row scanner) (*slot.LocationSlot, error) {
	var raw, site, area, zoneSeg, aisleSeg, bay, level, position, locationType, role, status string
	var dockFlow *string
	var activities []string
	var maxWeightKg, maxVolumeM3 *float64
	var xM, yM, zM, widthM, depthM, heightM *float64
	var pickSequence *int
	var version int
	var handlingUnit, gln, spotKind *string
	var period outOfServiceColumns

	if err := row.Scan(&raw, &site, &area, &zoneSeg, &aisleSeg, &bay, &level, &position,
		&locationType, &role, &dockFlow, &activities, &maxWeightKg, &maxVolumeM3, &status,
		&xM, &yM, &zM, &widthM, &depthM, &heightM, &pickSequence, &version, &handlingUnit, &gln, &spotKind,
		&period.reason, &period.since, &period.expectedBackAt); err != nil {
		return nil, err
	}

	code, err := shared.NewLocationCode(site, area, zoneSeg, aisleSeg, bay, level, position)
	if err != nil {
		return nil, err
	}
	capacity, err := capacityFromNullable(maxWeightKg, maxVolumeM3)
	if err != nil {
		return nil, err
	}
	st, err := shared.ParseStatus(status)
	if err != nil {
		return nil, err
	}
	locationRole, err := placement.ParseLocationRole(role)
	if err != nil {
		return nil, err
	}
	functional, err := functionalFromColumns(locationRole, dockFlow, activities)
	if err != nil {
		return nil, err
	}
	position3D, dimensions, err := geometryFromColumns(xM, yM, zM, widthM, depthM, heightM)
	if err != nil {
		return nil, err
	}
	rehydrated := slot.RehydrateLocationSlot(code, locationType, locationRole, functional, capacity, st, position3D, dimensions, pickSequence, version)
	if handlingUnit != nil {
		unit, err := shared.ParseHandlingUnit(*handlingUnit)
		if err != nil {
			return nil, err
		}
		rehydrated.WithPersistedHandlingUnit(unit)
	}
	restoreIdentity(rehydrated, gln, spotKind)
	if err := restorePeriod(rehydrated, period); err != nil {
		return nil, err
	}
	return rehydrated, nil
}

// restoreIdentity puts the optional GLN and spot kind read from their
// nullable columns back on a rehydrated slot (ADR-0045).
func restoreIdentity(s *slot.LocationSlot, gln, spotKind *string) {
	var g shared.GLN
	if gln != nil {
		g = shared.GLN(*gln)
	}
	var k shared.SpotKind
	if spotKind != nil {
		k = shared.SpotKind(*spotKind)
	}
	s.WithPersistedIdentity(g, k)
}

// nullableDockFlow returns functional's DockFlow as a pointer, or nil when
// it is empty — the shape for every slot whose role is not Dock.
func nullableDockFlow(functional slot.FunctionalAttributes) *string {
	if functional.DockFlow() == "" {
		return nil
	}
	flow := string(functional.DockFlow())
	return &flow
}

// activityColumn returns functional's Activities as a plain string slice
// for the TEXT[] column, or nil when there are none — the shape for every
// slot whose role is not WorkCenter.
func activityColumn(functional slot.FunctionalAttributes) []string {
	activities := functional.Activities()
	if len(activities) == 0 {
		return nil
	}
	out := make([]string, 0, len(activities))
	for _, a := range activities {
		out = append(out, string(a))
	}
	return out
}

// functionalFromColumns rebuilds FunctionalAttributes from the possibly-NULL
// stored dockFlow/activities columns, for the given role.
func functionalFromColumns(role placement.LocationRole, dockFlow *string, activities []string) (slot.FunctionalAttributes, error) {
	var flow slot.DockFlow
	if dockFlow != nil {
		flow = slot.DockFlow(*dockFlow)
	}
	var parsed []slot.Activity
	for _, raw := range activities {
		parsed = append(parsed, slot.Activity(raw))
	}
	return slot.NewFunctionalAttributes(role, flow, parsed)
}

// nullablePositionX/Y/Z return position's respective coordinate as a
// pointer, or nil when no geometry has ever been set (ADR-0017) — the
// all-or-nothing shape the 0003_geometry check constraint enforces.
func nullablePositionX(position shared.Point3D) *float64 {
	if position.IsZero() {
		return nil
	}
	v := position.XM()
	return &v
}

func nullablePositionY(position shared.Point3D) *float64 {
	if position.IsZero() {
		return nil
	}
	v := position.YM()
	return &v
}

func nullablePositionZ(position shared.Point3D) *float64 {
	if position.IsZero() {
		return nil
	}
	v := position.ZM()
	return &v
}

// nullableDimensionWidth/Depth/Height return dimensions's respective extent
// as a pointer, or nil when no geometry has ever been set (ADR-0017).
func nullableDimensionWidth(dimensions shared.Dimensions) *float64 {
	if dimensions.IsZero() {
		return nil
	}
	v := dimensions.WidthM()
	return &v
}

func nullableDimensionDepth(dimensions shared.Dimensions) *float64 {
	if dimensions.IsZero() {
		return nil
	}
	v := dimensions.DepthM()
	return &v
}

func nullableDimensionHeight(dimensions shared.Dimensions) *float64 {
	if dimensions.IsZero() {
		return nil
	}
	v := dimensions.HeightM()
	return &v
}

// geometryFromColumns rebuilds a slot's Point3D/Dimensions from the
// possibly-all-NULL stored columns. The 0003_geometry check constraint
// guarantees the six columns are either all NULL or all set, so seeing xM
// non-nil is sufficient to know the rest are too.
func geometryFromColumns(xM, yM, zM, widthM, depthM, heightM *float64) (shared.Point3D, shared.Dimensions, error) {
	if xM == nil {
		return shared.Point3D{}, shared.Dimensions{}, nil
	}
	position, err := shared.NewPoint3D(*xM, *yM, *zM)
	if err != nil {
		return shared.Point3D{}, shared.Dimensions{}, err
	}
	dimensions, err := shared.NewDimensions(*widthM, *depthM, *heightM)
	if err != nil {
		return shared.Point3D{}, shared.Dimensions{}, err
	}
	return position, dimensions, nil
}

// automatedStoragePerAisleIndex is migration 0014's partial unique index.
const automatedStoragePerAisleIndex = "uq_location_slots_automated_storage_per_aisle"

// isUniqueViolation reports a unique_violation (SQLSTATE 23505) raised by the
// named constraint or index.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}
