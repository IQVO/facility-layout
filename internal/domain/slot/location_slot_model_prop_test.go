package slot_test

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// propSlotModel is what a LocationSlot must look like after any sequence of operations, written from the
// documented rules (ADR-0005/0016/0017/0040/0045/0052), not from the aggregate's code.
type propSlotModel struct {
	status       shared.Status
	handlingUnit shared.HandlingUnit
	gln          shared.GLN
	spotKind     shared.SpotKind
	hasGeometry  bool
	position     shared.Point3D
	dimensions   shared.Dimensions
	pickSequence *int
	reason       shared.OutOfServiceReason
	since        time.Time
	expectedBack *time.Time
	isYard       bool
}

// propSlotHarness drives one slot and its model side by side, one method per action.
type propSlotHarness struct {
	slot  *slot.LocationSlot
	model propSlotModel
	now   time.Time
}

func newPropSlotHarness(t *rapid.T) *propSlotHarness {
	role := rapid.SampledFrom([]placement.LocationRole{placement.Storage, placement.Yard, placement.Dock, placement.WorkCenter, placement.RoleStaging}).Draw(t, "role")
	code, err := shared.ParseLocationCode("WH1-STOR-AMB-A07-03-02-B")
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	capacity := shared.Capacity{}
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
	return &propSlotHarness{slot: s, model: propSlotModel{status: shared.Active, isYard: role == placement.Yard}, now: time.Date(2026, 10, 8, 14, 0, 0, 0, time.UTC)}
}

// expect compares the aggregate's answer with the model's expected sentinel (nil = accepted).
func (h *propSlotHarness) expect(t *rapid.T, op string, got, want error) bool {
	if !errors.Is(got, want) || (want == nil) != (got == nil) {
		t.Fatalf("%s: got %v, want %v", op, got, want)
	}
	return want == nil
}

func (h *propSlotHarness) frozen() error {
	if h.model.status == shared.Decommissioned {
		return slot.ErrSlotDecommissioned
	}
	return nil
}

func (h *propSlotHarness) decommission(t *rapid.T) {
	var want error
	if h.model.status == shared.Decommissioned {
		want = slot.ErrAlreadyDecommissioned
	}
	if h.expect(t, "Decommission", h.slot.Decommission(), want) {
		h.model.status = shared.Decommissioned
		h.model.reason, h.model.since, h.model.expectedBack = "", time.Time{}, nil
	}
}

func (h *propSlotHarness) declareHandlingUnit(t *rapid.T) {
	unit := rapid.SampledFrom([]shared.HandlingUnit{"EACH", "CASE", "PALLET", "", "each", "BOX"}).Draw(t, "unit")
	want := h.frozen()
	if want == nil && unit != "EACH" && unit != "CASE" && unit != "PALLET" {
		want = shared.ErrUnknownHandlingUnit
	}
	if h.expect(t, "DeclareHandlingUnit("+string(unit)+")", h.slot.DeclareHandlingUnit(unit), want) {
		h.model.handlingUnit = unit
	}
}

func (h *propSlotHarness) setGeometry(t *rapid.T) {
	var pos shared.Point3D
	if rapid.Bool().Draw(t, "realPosition") {
		pos, _ = shared.NewPoint3D(rapid.Float64Range(-50, 50).Draw(t, "x"), rapid.Float64Range(-50, 50).Draw(t, "y"), rapid.Float64Range(0, 9).Draw(t, "z"))
	}
	var dims shared.Dimensions
	if rapid.Bool().Draw(t, "realDimensions") {
		dims, _ = shared.NewDimensions(rapid.Float64Range(0.1, 3).Draw(t, "w"), rapid.Float64Range(0.1, 3).Draw(t, "d"), rapid.Float64Range(0.1, 3).Draw(t, "h"))
	}
	want := h.frozen()
	if want == nil && pos.IsZero() {
		want = shared.ErrInvalidZ
	}
	if want == nil && dims.IsZero() {
		want = shared.ErrInvalidDimensions
	}
	if h.expect(t, "SetGeometry", h.slot.SetGeometry(pos, dims), want) {
		h.model.hasGeometry, h.model.position, h.model.dimensions = true, pos, dims
	}
}

func (h *propSlotHarness) setPickSequence(t *rapid.T) {
	seq := rapid.IntRange(-3, 500).Draw(t, "sequence")
	want := h.frozen()
	if want == nil && seq < 0 {
		want = slot.ErrNegativePickSequence
	}
	if h.expect(t, "SetPickSequence", h.slot.SetPickSequence(seq), want) {
		h.model.pickSequence = &seq
	}
}

func (h *propSlotHarness) takeOutOfService(t *rapid.T) {
	reason := rapid.SampledFrom([]shared.OutOfServiceReason{"REPAIR", "CLEANING", "DAMAGE", "INSPECTION", "OTHER", "", "repair", "BROKEN"}).Draw(t, "reason")
	var back *time.Time
	switch rapid.IntRange(0, 3).Draw(t, "back") {
	case 1:
		v := h.now.Add(-time.Hour)
		back = &v
	case 2:
		v := h.now
		back = &v
	case 3:
		v := h.now.Add(time.Duration(rapid.IntRange(1, 1000).Draw(t, "hours")) * time.Hour)
		back = &v
	}
	_, reasonErr := shared.ParseOutOfServiceReason(string(reason))
	var want error
	switch {
	case h.model.status == shared.Decommissioned:
		want = slot.ErrSlotDecommissioned
	case h.model.status == shared.UnderMaintenance:
		want = slot.ErrAlreadyOutOfService
	case reasonErr != nil:
		want = shared.ErrUnknownOutOfServiceReason
	case back != nil && !back.After(h.now):
		want = shared.ErrExpectedBackNotAfterNow
	}
	if h.expect(t, "TakeOutOfService", h.slot.TakeOutOfService(reason, back, h.now), want) {
		h.model.status, h.model.reason, h.model.since, h.model.expectedBack = shared.UnderMaintenance, reason, h.now, back
	}
	h.now = h.now.Add(time.Minute)
}

func (h *propSlotHarness) returnToService(t *rapid.T) {
	var want error
	switch h.model.status {
	case shared.Decommissioned:
		want = slot.ErrSlotDecommissioned
	case shared.Active:
		want = slot.ErrNotOutOfService
	}
	ended, err := h.slot.ReturnToService()
	if h.expect(t, "ReturnToService", err, want) {
		if ended.Reason != h.model.reason || !ended.Since.Equal(h.model.since) || !propSameInstant(ended.ExpectedBackAt, h.model.expectedBack) {
			t.Fatalf("ReturnToService ended %+v, the period taken was %v since %v back %v", ended, h.model.reason, h.model.since, h.model.expectedBack)
		}
		h.model.status, h.model.reason, h.model.since, h.model.expectedBack = shared.Active, "", time.Time{}, nil
	}
}

func (h *propSlotHarness) assignGLN(t *rapid.T) {
	gln := rapid.SampledFrom([]shared.GLN{"4006381333931", "0614141000012", "4006381333932", "123", ""}).Draw(t, "gln")
	want := h.frozen()
	if want == nil && gln != "4006381333931" && gln != "0614141000012" {
		want = shared.ErrInvalidGLN
	}
	if h.expect(t, "AssignGLN("+string(gln)+")", h.slot.AssignGLN(gln), want) {
		h.model.gln = gln
	}
}

func (h *propSlotHarness) assignSpotKind(t *rapid.T) {
	kind := rapid.SampledFrom([]shared.SpotKind{"PARKING", "HOLDING", "REEFER_PLUG", "HAZMAT", "STAGING_LANE", "", "parking", "LOT"}).Draw(t, "kind")
	known := map[shared.SpotKind]bool{"PARKING": true, "HOLDING": true, "REEFER_PLUG": true, "HAZMAT": true, "STAGING_LANE": true}
	want := h.frozen()
	switch {
	case want != nil:
	case !known[kind]:
		want = shared.ErrUnknownSpotKind
	case !h.model.isYard:
		want = slot.ErrSpotKindNotAllowed
	}
	if h.expect(t, "AssignSpotKind("+string(kind)+")", h.slot.AssignSpotKind(kind), want) {
		h.model.spotKind = kind
	}
}

func propSameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// check compares every observable of the aggregate with the model after each step, so a refused operation
// that changed something, or an accepted one that changed the wrong thing, is caught at once.
func (h *propSlotHarness) check(t *rapid.T) {
	s, m := h.slot, h.model
	if s.Status() != m.status || s.IsActive() != (m.status == shared.Active) {
		t.Fatalf("status %q (active %v), model %q", s.Status(), s.IsActive(), m.status)
	}
	if s.HandlingUnit() != m.handlingUnit || s.GLN() != m.gln || s.SpotKind() != m.spotKind {
		t.Fatalf("identity: unit %q gln %q spot %q, model %q %q %q", s.HandlingUnit(), s.GLN(), s.SpotKind(), m.handlingUnit, m.gln, m.spotKind)
	}
	h.checkGeometry(t)
	h.checkPeriod(t)
}

func (h *propSlotHarness) checkGeometry(t *rapid.T) {
	s, m := h.slot, h.model
	if s.Position().IsZero() == m.hasGeometry || s.Dimensions().IsZero() == m.hasGeometry || (m.hasGeometry && (s.Position() != m.position || s.Dimensions() != m.dimensions)) {
		t.Fatalf("geometry %+v %+v, model has geometry %v", s.Position(), s.Dimensions(), m.hasGeometry)
	}
	if got := s.PickSequence(); (got == nil) != (m.pickSequence == nil) || (got != nil && *got != *m.pickSequence) {
		t.Fatalf("pick sequence %v, model %v", got, m.pickSequence)
	}
}

func (h *propSlotHarness) checkPeriod(t *rapid.T) {
	s, m := h.slot, h.model
	period, out := s.OutOfService()
	if out != (m.status == shared.UnderMaintenance) {
		t.Fatalf("OutOfService present = %v, status %q", out, m.status)
	}
	if out && (period.Reason != m.reason || !period.Since.Equal(m.since) || !propSameInstant(period.ExpectedBackAt, m.expectedBack)) {
		t.Fatalf("period %+v, model %v since %v back %v", period, m.reason, m.since, m.expectedBack)
	}
}

// TestLocationSlotModelProp: any sequence of the slot's operations is checked against the documented rules: the
// exact refusal for each bad input in the documented check order, nothing changes when an operation is
// refused, a Decommissioned slot is frozen for good, an out-of-service period exists exactly while the slot is
// UnderMaintenance and is what ReturnToService reports, and a spot kind sticks only to a Yard slot.
func TestLocationSlotModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		h := newPropSlotHarness(t)
		h.check(t)
		t.Repeat(map[string]func(*rapid.T){
			"decommission":        h.decommission,
			"declareHandlingUnit": h.declareHandlingUnit,
			"setGeometry":         h.setGeometry,
			"setPickSequence":     h.setPickSequence,
			"takeOutOfService":    h.takeOutOfService,
			"returnToService":     h.returnToService,
			"assignGLN":           h.assignGLN,
			"assignSpotKind":      h.assignSpotKind,
			"":                    h.check,
		})
	})
}
