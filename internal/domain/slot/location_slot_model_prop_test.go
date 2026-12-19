package slot_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// slotModel is what a LocationSlot must look like after any sequence of commands, written from the documented
// rules (ADR-0005/0016/0017/0040/0045/0052/0053), not from the aggregate's code. legacy marks a slot stored
// UnderMaintenance before out-of-service periods were recorded: it reads as reason OTHER with a zero since.
type slotModel struct {
	role         placement.LocationRole
	status       shared.Status
	legacy       bool
	handlingUnit shared.HandlingUnit
	gln          shared.GLN
	spotKind     shared.SpotKind
	position     shared.Point3D
	dimensions   shared.Dimensions
	pickSet      bool
	pick         int
	reason       shared.OutOfServiceReason
	since        time.Time
	backSet      bool
	back         time.Time
}

// slotView is every observable of a LocationSlot, flattened so two of them compare with reflect.DeepEqual.
type slotView struct {
	Code, LocationType, Functional string
	Role                           placement.LocationRole
	Capacity                       shared.Capacity
	Status                         shared.Status
	Active                         bool
	HandlingUnit                   shared.HandlingUnit
	GLN                            shared.GLN
	SpotKind                       shared.SpotKind
	Position                       shared.Point3D
	Dimensions                     shared.Dimensions
	PickSet                        bool
	Pick                           int
	Out                            bool
	Reason                         shared.OutOfServiceReason
	Since                          time.Time
	BackSet                        bool
	Back                           time.Time
	Version                        int
}

func viewOfSlot(s *slot.LocationSlot) slotView {
	v := slotView{
		Code: s.Code().String(), LocationType: s.LocationType(), Functional: s.Functional().String(), Role: s.Role(),
		Capacity: s.Capacity(), Status: s.Status(), Active: s.IsActive(), HandlingUnit: s.HandlingUnit(), GLN: s.GLN(),
		SpotKind: s.SpotKind(), Position: s.Position(), Dimensions: s.Dimensions(), Version: s.Version(),
	}
	if p := s.PickSequence(); p != nil {
		v.PickSet, v.Pick = true, *p
	}
	period, out := s.OutOfService()
	v.Out, v.Reason, v.Since = out, period.Reason, period.Since
	if period.ExpectedBackAt != nil {
		v.BackSet, v.Back = true, *period.ExpectedBackAt
	}
	return v
}

// slotHarness drives one slot and its model side by side, one method per command.
type slotHarness struct {
	s       *slot.LocationSlot
	m       slotModel
	fixed   slotView // the identity fields no command may change
	now     time.Time
	cov     *modelCoverage
	initial string
}

var slotRoles = []placement.LocationRole{placement.Storage, placement.Yard, placement.Dock, placement.WorkCenter, placement.RoleStaging}

func newSlotHarness(t *rapid.T, cov *modelCoverage) *slotHarness {
	role := rapid.SampledFrom(slotRoles).Draw(t, "role")
	code, err := shared.ParseLocationCode("WH1-STOR-AMB-A07-03-02-B")
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	built, capacity := newSlotOfRole(t, code, role)
	h := &slotHarness{s: built, m: slotModel{role: role, status: shared.Active}, now: time.Date(2026, 10, 8, 14, 0, 0, 0, time.UTC), cov: cov, initial: "new"}
	// A quarter of the runs start from a slot stored UnderMaintenance before periods were recorded
	// (ADR-0053), the only way RecordLegacyOutOfServicePeriod has anything to do.
	if rapid.IntRange(0, 3).Draw(t, "legacyStart") == 0 {
		h.s = slot.RehydrateLocationSlot(code, built.LocationType(), role, built.Functional(), built.Capacity(), shared.UnderMaintenance, shared.Point3D{}, shared.Dimensions{}, nil, 1)
		h.m.status, h.m.legacy, h.m.reason, h.initial = shared.UnderMaintenance, true, shared.OutOfServiceOther, "legacy"
	}
	// The identity fields are what the slot was built from, written out here (not read back from it).
	h.fixed = slotView{Code: "WH1-STOR-AMB-A07-03-02-B", LocationType: "PropType", Role: role, Capacity: capacity, Functional: map[placement.LocationRole]string{
		placement.Dock: "dockFlow=Inbound", placement.WorkCenter: "activities=Pack",
	}[role], Version: map[string]int{"new": 0, "legacy": 1}[h.initial]}
	return h
}

func newSlotOfRole(t *rapid.T, code shared.LocationCode, role placement.LocationRole) (*slot.LocationSlot, shared.Capacity) {
	capacity := shared.Capacity{}
	var err error
	if role.RequiresCapacity() {
		if capacity, err = shared.NewCapacity(500, 1.2); err != nil {
			t.Fatalf("capacity: %v", err)
		}
	}
	functional := slot.FunctionalAttributes{}
	switch role {
	case placement.Dock:
		functional, err = slot.NewFunctionalAttributes(role, slot.DockFlow("Inbound"), nil)
	case placement.WorkCenter:
		functional, err = slot.NewFunctionalAttributes(role, "", []slot.Activity{"Pack"})
	}
	if err != nil {
		t.Fatalf("functional attributes: %v", err)
	}
	locationType, err := placement.NewLocationType("PropType", role, capacity)
	if err != nil {
		t.Fatalf("location type: %v", err)
	}
	s, err := slot.NewLocationSlot(code, locationType, shared.Capacity{}, functional,
		placement.ZoneAttributes{ZoneID: code.ZoneID(), ZoneCode: code.Zone(), TemperatureClass: shared.Ambient}, nil)
	if err != nil {
		t.Fatalf("NewLocationSlot: %v", err)
	}
	return s, capacity
}

// expect checks the aggregate's answer against the model's predicted refusal (nil = accepted), counts the
// outcome and, when accepted, applies the model update. A refusal must change nothing, which the next check
// (and the explicit before/after comparison here) proves.
func (h *slotHarness) expect(t *rapid.T, op string, got, want error, before slotView, apply func()) {
	switch {
	case want != nil && !errors.Is(got, want):
		t.Fatalf("%s: got %v, want %v", op, got, want)
	case want == nil && got != nil:
		t.Fatalf("%s: refused with %v, the model accepts it", op, got)
	case want != nil:
		h.cov.action(op + "/refused")
		if after := viewOfSlot(h.s); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: refused, but the slot changed\nbefore %+v\nafter  %+v", op, before, after)
		}
	default:
		h.cov.action(op + "/ok")
		apply()
	}
}

func (h *slotHarness) frozen() error {
	if h.m.status == shared.Decommissioned {
		return slot.ErrSlotDecommissioned
	}
	return nil
}

func (h *slotHarness) clearPeriod() {
	h.m.legacy, h.m.reason, h.m.since, h.m.backSet, h.m.back = false, "", time.Time{}, false, time.Time{}
}

func (h *slotHarness) decommission(t *rapid.T) {
	var want error
	if h.m.status == shared.Decommissioned {
		want = slot.ErrAlreadyDecommissioned
	}
	before := viewOfSlot(h.s)
	h.expect(t, "Decommission", h.s.Decommission(), want, before, func() {
		h.m.status = shared.Decommissioned
		h.clearPeriod()
	})
}

func (h *slotHarness) declareHandlingUnit(t *rapid.T) {
	unit := rapid.SampledFrom([]shared.HandlingUnit{"EACH", "CASE", "PALLET", "", "each", "BOX"}).Draw(t, "unit")
	want := h.frozen()
	if want == nil && unit != "EACH" && unit != "CASE" && unit != "PALLET" {
		want = shared.ErrUnknownHandlingUnit
	}
	before := viewOfSlot(h.s)
	h.expect(t, "DeclareHandlingUnit", h.s.DeclareHandlingUnit(unit), want, before, func() { h.m.handlingUnit = unit })
}

func (h *slotHarness) setGeometry(t *rapid.T) {
	var pos shared.Point3D
	if rapid.IntRange(0, 3).Draw(t, "realPosition") > 0 {
		pos, _ = shared.NewPoint3D(rapid.Float64Range(-50, 50).Draw(t, "x"), rapid.Float64Range(-50, 50).Draw(t, "y"), rapid.Float64Range(0, 9).Draw(t, "z"))
	}
	var dims shared.Dimensions
	if rapid.IntRange(0, 3).Draw(t, "realDimensions") > 0 {
		dims, _ = shared.NewDimensions(rapid.Float64Range(0.1, 3).Draw(t, "w"), rapid.Float64Range(0.1, 3).Draw(t, "d"), rapid.Float64Range(0.1, 3).Draw(t, "h"))
	}
	want := h.frozen()
	if want == nil && pos.IsZero() {
		want = shared.ErrInvalidZ
	}
	if want == nil && dims.IsZero() {
		want = shared.ErrInvalidDimensions
	}
	before := viewOfSlot(h.s)
	h.expect(t, "SetGeometry", h.s.SetGeometry(pos, dims), want, before, func() { h.m.position, h.m.dimensions = pos, dims })
}

func (h *slotHarness) setPickSequence(t *rapid.T) {
	seq := rapid.SampledFrom([]int{-1, 0, 1, 7, 500, -3}).Draw(t, "sequence")
	want := h.frozen()
	if want == nil && seq < 0 {
		want = slot.ErrNegativePickSequence
	}
	before := viewOfSlot(h.s)
	h.expect(t, "SetPickSequence", h.s.SetPickSequence(seq), want, before, func() { h.m.pickSet, h.m.pick = true, seq })
}

func (h *slotHarness) drawBack(t *rapid.T) *time.Time {
	var back time.Time
	switch rapid.IntRange(0, 3).Draw(t, "back") {
	case 0:
		return nil
	case 1:
		back = h.now.Add(-time.Hour)
	case 2:
		back = h.now
	default:
		back = h.now.Add(time.Duration(rapid.IntRange(1, 1000).Draw(t, "hours")) * time.Hour)
	}
	return &back
}

func predictTakeOutOfService(status shared.Status, reason shared.OutOfServiceReason, back *time.Time, now time.Time) error {
	known := map[shared.OutOfServiceReason]bool{"REPAIR": true, "CLEANING": true, "DAMAGE": true, "INSPECTION": true, "OTHER": true}
	switch {
	case status == shared.Decommissioned:
		return slot.ErrSlotDecommissioned
	case status == shared.UnderMaintenance:
		return slot.ErrAlreadyOutOfService
	case !known[reason]:
		return shared.ErrUnknownOutOfServiceReason
	case back != nil && !back.After(now):
		return shared.ErrExpectedBackNotAfterNow
	}
	return nil
}

func (h *slotHarness) takeOutOfService(t *rapid.T) {
	reason := rapid.SampledFrom([]shared.OutOfServiceReason{"REPAIR", "CLEANING", "DAMAGE", "INSPECTION", "OTHER", "", "repair", "BROKEN"}).Draw(t, "reason")
	back := h.drawBack(t)
	want := predictTakeOutOfService(h.m.status, reason, back, h.now)
	before := viewOfSlot(h.s)
	h.expect(t, "TakeOutOfService", h.s.TakeOutOfService(reason, back, h.now), want, before, func() {
		h.m.status, h.m.legacy, h.m.reason, h.m.since = shared.UnderMaintenance, false, reason, h.now
		h.m.backSet, h.m.back = back != nil, time.Time{}
		if back != nil {
			h.m.back = *back
			// The slot keeps its own copy: the caller's pointer is not shared state.
			*back = back.Add(time.Hour)
		}
	})
	h.now = h.now.Add(time.Minute)
}

func (h *slotHarness) returnToService(t *rapid.T) {
	var want error
	switch h.m.status {
	case shared.Decommissioned:
		want = slot.ErrSlotDecommissioned
	case shared.Active:
		want = slot.ErrNotOutOfService
	}
	before := viewOfSlot(h.s)
	ended, err := h.s.ReturnToService()
	h.expect(t, "ReturnToService", err, want, before, func() {
		gotBack := ended.ExpectedBackAt != nil
		if ended.Reason != h.m.reason || !ended.Since.Equal(h.m.since) || gotBack != h.m.backSet || (gotBack && !ended.ExpectedBackAt.Equal(h.m.back)) {
			t.Fatalf("ReturnToService ended %+v, the model's period is %v since %v back %v/%v", ended, h.m.reason, h.m.since, h.m.backSet, h.m.back)
		}
		h.m.status = shared.Active
		h.clearPeriod()
	})
	if want != nil && !reflect.DeepEqual(ended, shared.OutOfService{}) {
		t.Fatalf("a refused ReturnToService reported a period: %+v", ended)
	}
}

func (h *slotHarness) recordLegacyPeriod(t *rapid.T) {
	since := h.now.Add(-time.Duration(rapid.IntRange(0, 100).Draw(t, "ago")) * time.Hour)
	want := h.m.status == shared.UnderMaintenance && h.m.legacy
	before := viewOfSlot(h.s)
	got := h.s.RecordLegacyOutOfServicePeriod(since)
	if got != want {
		t.Fatalf("RecordLegacyOutOfServicePeriod = %v, the model says %v (status %s, legacy %v)", got, want, h.m.status, h.m.legacy)
	}
	if !want {
		h.cov.action("RecordLegacyOutOfServicePeriod/noop")
		if after := viewOfSlot(h.s); !reflect.DeepEqual(before, after) {
			t.Fatalf("a no-op legacy record changed the slot\nbefore %+v\nafter  %+v", before, after)
		}
		return
	}
	h.cov.action("RecordLegacyOutOfServicePeriod/ok")
	h.m.legacy, h.m.reason, h.m.since, h.m.backSet = false, shared.OutOfServiceOther, since, false
}

func (h *slotHarness) assignGLN(t *rapid.T) {
	gln := rapid.SampledFrom([]shared.GLN{"4006381333931", "0614141000012", "4006381333932", "123", ""}).Draw(t, "gln")
	want := h.frozen()
	if want == nil && gln != "4006381333931" && gln != "0614141000012" {
		want = shared.ErrInvalidGLN
	}
	before := viewOfSlot(h.s)
	h.expect(t, "AssignGLN", h.s.AssignGLN(gln), want, before, func() { h.m.gln = gln })
}

func (h *slotHarness) assignSpotKind(t *rapid.T) {
	kind := rapid.SampledFrom([]shared.SpotKind{"PARKING", "HOLDING", "REEFER_PLUG", "HAZMAT", "STAGING_LANE", "", "parking", "LOT"}).Draw(t, "kind")
	known := map[shared.SpotKind]bool{"PARKING": true, "HOLDING": true, "REEFER_PLUG": true, "HAZMAT": true, "STAGING_LANE": true}
	want := h.frozen()
	switch {
	case want != nil:
	case !known[kind]:
		want = shared.ErrUnknownSpotKind
	case h.m.role != placement.Yard:
		want = slot.ErrSpotKindNotAllowed
	}
	before := viewOfSlot(h.s)
	h.expect(t, "AssignSpotKind", h.s.AssignSpotKind(kind), want, before, func() { h.m.spotKind = kind })
}

// wantView is the view the model predicts: the identity fields stay what the slot was built with.
func (h *slotHarness) wantView() slotView {
	m := h.m
	v := h.fixed
	v.Status, v.Active = m.status, m.status == shared.Active
	v.HandlingUnit, v.GLN, v.SpotKind = m.handlingUnit, m.gln, m.spotKind
	v.Position, v.Dimensions, v.PickSet, v.Pick = m.position, m.dimensions, m.pickSet, m.pick
	v.Out = m.status == shared.UnderMaintenance
	v.Reason, v.Since, v.BackSet, v.Back = m.reason, m.since, m.backSet, m.back
	return v
}

// check is the invariant: every observable matches the model, the out-of-service period exists exactly while
// the slot is UnderMaintenance, a spot kind only ever sits on a Yard slot, and rebuilding the slot from what a
// repository stores (RehydrateLocationSlot + the WithPersisted* restorers) gives the same slot.
func (h *slotHarness) check(t *rapid.T) {
	got := viewOfSlot(h.s)
	if want := h.wantView(); !reflect.DeepEqual(got, want) {
		t.Fatalf("slot differs from the model\ngot  %+v\nwant %+v", got, want)
	}
	if got.SpotKind != "" && got.Role != placement.Yard {
		t.Fatalf("spot kind %q on a %s slot", got.SpotKind, got.Role)
	}
	h.checkRestore(t, got)
	h.cov.state(string(h.m.status))
	if h.m.legacy {
		h.cov.state("legacy-period")
	}
	if h.m.spotKind != "" {
		h.cov.state("yard-spot")
	}
}

func (h *slotHarness) checkRestore(t *rapid.T, got slotView) {
	s := h.s
	var period *shared.OutOfService
	if p, out := s.OutOfService(); out && !h.m.legacy {
		period = &p
	}
	restored := slot.RehydrateLocationSlot(s.Code(), s.LocationType(), s.Role(), s.Functional(), s.Capacity(), s.Status(),
		s.Position(), s.Dimensions(), s.PickSequence(), s.Version()).
		WithPersistedHandlingUnit(s.HandlingUnit()).WithPersistedIdentity(s.GLN(), s.SpotKind()).WithPersistedOutOfService(period)
	if back := viewOfSlot(restored); !reflect.DeepEqual(back, got) {
		t.Fatalf("Rehydrate(stored slot) differs from the slot\nslot     %+v\nrestored %+v", got, back)
	}
	if recorded := restored.RecordLegacyOutOfServicePeriod(h.now); recorded != (h.m.status == shared.UnderMaintenance && h.m.legacy) {
		t.Fatalf("restored slot: RecordLegacyOutOfServicePeriod = %v (status %s, legacy %v)", recorded, h.m.status, h.m.legacy)
	}
}

func runSlotModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newSlotHarness(t, cov)
		h.check(t)
		t.Repeat(map[string]func(*rapid.T){
			"Decommission":                   h.decommission,
			"DeclareHandlingUnit":            h.declareHandlingUnit,
			"SetGeometry":                    h.setGeometry,
			"SetPickSequence":                h.setPickSequence,
			"TakeOutOfService":               h.takeOutOfService,
			"ReturnToService":                h.returnToService,
			"RecordLegacyOutOfServicePeriod": h.recordLegacyPeriod,
			"AssignGLN":                      h.assignGLN,
			"AssignSpotKind":                 h.assignSpotKind,
			"":                               h.check,
		})
	})
}

// TestLocationSlotModelProp: any sequence of the slot's commands (legal and illegal for the current state)
// is checked against an independent model of the documented rules: the exact refusal for each bad input in the
// documented check order, nothing changes when a command is refused, a Decommissioned slot is frozen for good,
// an out-of-service period exists exactly while the slot is UnderMaintenance and is what ReturnToService
// reports, a slot stored UnderMaintenance without a period gets exactly one legacy period, a spot kind sticks
// only to a Yard slot, and Rehydrate of the stored slot equals the slot.
func TestLocationSlotModelProp(t *testing.T) {
	runSlotModel(t, nil)
}

// TestLocationSlotModelPropCoverage: at rapid's default check count the generators run every command both
// accepted and refused and reach every lifecycle state (Active, UnderMaintenance with a recorded or a legacy
// period, Decommissioned) and a yard spot kind; otherwise the model test above would pass without testing.
func TestLocationSlotModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runSlotModel(t, cov)
	var actions []string
	for _, a := range []string{"Decommission", "DeclareHandlingUnit", "SetGeometry", "SetPickSequence", "TakeOutOfService", "ReturnToService", "AssignGLN", "AssignSpotKind"} {
		actions = append(actions, a+"/ok", a+"/refused")
	}
	actions = append(actions, "RecordLegacyOutOfServicePeriod/ok", "RecordLegacyOutOfServicePeriod/noop")
	cov.require(t, actions, []string{"Active", "UnderMaintenance", "Decommissioned", "legacy-period", "yard-spot"})
}
