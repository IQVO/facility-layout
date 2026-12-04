package usecases_test

import (
	"context"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// countingZoneRepo counts Save calls over the in-memory double. The
// in-memory ZoneRepo stores the aggregate pointer, so a command's
// mutation is visible in the store without any Save: counting the writes
// is the only way a test can prove a no-op wrote nothing.
type countingZoneRepo struct {
	ports.ZoneRepo
	saves int
}

func (r *countingZoneRepo) Save(ctx context.Context, z *zone.Zone) error {
	r.saves++
	return r.ZoneRepo.Save(ctx, z)
}

const trafficZoneID = "WH1-STOR-AMB"

// trafficModeHarness wires DeclareZoneTrafficMode over the in-memory
// doubles with one registered zone (WH1-STOR-AMB) behind a counting repo.
func trafficModeHarness(t *testing.T) (*harness, *usecases.DeclareZoneTrafficMode, *countingZoneRepo) {
	t.Helper()
	h := newHarness(t)
	h.seedAmbientAisle()
	counting := &countingZoneRepo{ZoneRepo: h.zones}
	uc := &usecases.DeclareZoneTrafficMode{Zones: counting, Events: h.publisher, Clock: h.clock}
	return h, uc, counting
}

// trafficModeDeclarations returns every ZoneTrafficModeDeclared published
// so far, in order.
func trafficModeDeclarations(h *harness) []shared.ZoneTrafficModeDeclared {
	h.t.Helper()
	var out []shared.ZoneTrafficModeDeclared
	for _, e := range h.publisher.Events() {
		if d, ok := e.(shared.ZoneTrafficModeDeclared); ok {
			out = append(out, d)
		}
	}
	return out
}

func TestDeclareZoneTrafficMode(t *testing.T) {
	t.Run("a change saves once and publishes exactly one ZoneTrafficModeDeclared with previous and next", testDeclareZoneTrafficModeChange)
	t.Run("declaring the current mode writes nothing and publishes nothing", testDeclareZoneTrafficModeNoOp)
	t.Run("an unknown zone is the not-found error", testDeclareZoneTrafficModeUnknownZone)
	t.Run("an unknown mode refuses before touching the zone", testDeclareZoneTrafficModeUnknownMode)
	t.Run("a decommissioned zone refuses", testDeclareZoneTrafficModeDecommissioned)
}

func testDeclareZoneTrafficModeChange(t *testing.T) {
	h, uc, counting := trafficModeHarness(t)
	publishedBefore := len(h.publisher.Events())

	z, err := uc.Execute(h.ctx(), trafficZoneID, "ROBOT_ONLY")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if z.TrafficMode() != shared.TrafficModeRobotOnly {
		t.Fatalf("returned zone mode = %q, want ROBOT_ONLY", z.TrafficMode())
	}
	if counting.saves != 1 {
		t.Fatalf("saves = %d, want exactly 1", counting.saves)
	}
	if got := len(h.publisher.Events()) - publishedBefore; got != 1 {
		t.Fatalf("published %d events for one change, want exactly 1: %v", got, h.publishedEventNames())
	}
	declared := trafficModeDeclarations(h)
	if len(declared) != 1 {
		t.Fatalf("ZoneTrafficModeDeclared count = %d, want 1", len(declared))
	}
	e := declared[0]
	if e.ZoneID != trafficZoneID || e.SiteCode != "WH1" {
		t.Fatalf("event identity = %q / %q", e.ZoneID, e.SiteCode)
	}
	if e.PreviousTrafficMode != shared.TrafficModePedestrian || e.TrafficMode != shared.TrafficModeRobotOnly {
		t.Fatalf("event modes = %q -> %q, want PEDESTRIAN -> ROBOT_ONLY", e.PreviousTrafficMode, e.TrafficMode)
	}
	if !e.DeclaredAt.Equal(fixedNow) {
		t.Fatalf("declaredAt = %v, want the clock's %v", e.DeclaredAt, fixedNow)
	}
	stored, err := h.zones.FindByID(h.ctx(), trafficZoneID)
	if err != nil || stored == nil {
		t.Fatalf("stored zone: %v", err)
	}
	if stored.TrafficMode() != shared.TrafficModeRobotOnly {
		t.Fatalf("not persisted: %q", stored.TrafficMode())
	}
	assertSecondDeclaration(t, h, uc, counting)
}

// assertSecondDeclaration proves the second change announces the mode the
// zone had after the first one, not the original default.
func assertSecondDeclaration(t *testing.T, h *harness, uc *usecases.DeclareZoneTrafficMode, counting *countingZoneRepo) {
	t.Helper()
	if _, err := uc.Execute(h.ctx(), trafficZoneID, "SHARED"); err != nil {
		t.Fatalf("second declaration: %v", err)
	}
	declared := trafficModeDeclarations(h)
	if len(declared) != 2 || counting.saves != 2 {
		t.Fatalf("after a second change: events = %d saves = %d, want 2 and 2", len(declared), counting.saves)
	}
	if last := declared[1]; last.PreviousTrafficMode != shared.TrafficModeRobotOnly || last.TrafficMode != shared.TrafficModeShared {
		t.Fatalf("second event modes = %q -> %q, want ROBOT_ONLY -> SHARED", last.PreviousTrafficMode, last.TrafficMode)
	}
}

func testDeclareZoneTrafficModeNoOp(t *testing.T) {
	h, uc, counting := trafficModeHarness(t)
	publishedBefore := len(h.publisher.Events())

	z, err := uc.Execute(h.ctx(), trafficZoneID, "PEDESTRIAN")
	if err != nil {
		t.Fatalf("the default mode re-declared must not be an error: %v", err)
	}
	if z == nil || z.TrafficMode() != shared.TrafficModePedestrian {
		t.Fatalf("the zone must still be returned: %+v", z)
	}
	if counting.saves != 0 {
		t.Fatalf("a no-op saved %d times, want 0", counting.saves)
	}
	if got := len(h.publisher.Events()) - publishedBefore; got != 0 {
		t.Fatalf("a no-op published %d events, want 0: %v", got, h.publishedEventNames())
	}
	assertRedeclaredModeStaysNoOp(t, h, uc, counting)
}

// assertRedeclaredModeStaysNoOp re-declares a mode the zone just received
// and proves that, too, writes and publishes nothing.
func assertRedeclaredModeStaysNoOp(t *testing.T, h *harness, uc *usecases.DeclareZoneTrafficMode, counting *countingZoneRepo) {
	t.Helper()
	for _, mode := range []string{"ROBOT_ONLY", "ROBOT_ONLY"} {
		if _, err := uc.Execute(h.ctx(), trafficZoneID, mode); err != nil {
			t.Fatalf("declaring %s: %v", mode, err)
		}
	}
	if counting.saves != 1 || len(trafficModeDeclarations(h)) != 1 {
		t.Fatalf("after PEDESTRIAN->ROBOT_ONLY->ROBOT_ONLY: saves = %d events = %d, want 1 and 1", counting.saves, len(trafficModeDeclarations(h)))
	}
}

func testDeclareZoneTrafficModeUnknownZone(t *testing.T) {
	h, uc, counting := trafficModeHarness(t)
	_, err := uc.Execute(h.ctx(), "WH1-STOR-NOPE", "ROBOT_ONLY")
	assertErrorIs(t, err, usecases.ErrZoneNotFound)
	if counting.saves != 0 {
		t.Fatalf("an unknown zone saved %d times, want 0", counting.saves)
	}
	h.assertNotPublished("ZoneTrafficModeDeclared")
}

func testDeclareZoneTrafficModeUnknownMode(t *testing.T) {
	h, uc, counting := trafficModeHarness(t)
	for _, bad := range []string{"", "robot_only", "MIXED", "PEDESTRIAN "} {
		_, err := uc.Execute(h.ctx(), trafficZoneID, bad)
		assertErrorIs(t, err, shared.ErrUnknownTrafficMode)
	}
	if counting.saves != 0 {
		t.Fatalf("a refused mode saved %d times, want 0", counting.saves)
	}
	h.assertNotPublished("ZoneTrafficModeDeclared")
	stored, _ := h.zones.FindByID(h.ctx(), trafficZoneID)
	if stored.TrafficMode() != shared.TrafficModePedestrian {
		t.Fatalf("a refused mode changed the zone: %q", stored.TrafficMode())
	}
}

func testDeclareZoneTrafficModeDecommissioned(t *testing.T) {
	h, uc, counting := trafficModeHarness(t)
	stored, err := h.zones.FindByID(h.ctx(), trafficZoneID)
	if err != nil || stored == nil {
		t.Fatalf("seed zone: %v", err)
	}
	if err := stored.Decommission(); err != nil {
		t.Fatalf("decommission: %v", err)
	}
	_, err = uc.Execute(h.ctx(), trafficZoneID, "ROBOT_ONLY")
	assertErrorIs(t, err, zone.ErrZoneDecommissioned)
	if counting.saves != 0 {
		t.Fatalf("a decommissioned zone saved %d times, want 0", counting.saves)
	}
	h.assertNotPublished("ZoneTrafficModeDeclared")
}
