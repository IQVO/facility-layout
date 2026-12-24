package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/events"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/kafka"
	"github.com/claudioed/facility-layout/internal/adapters/outbound/memory"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// The service model: the location lifecycle (register, out of service, return, decommission, handling unit)
// plus the three idempotent PUT-style commands (site transfer capability, site role, zone traffic mode), run
// through the real use cases over the in-memory adapters. The Idempotency-Key middleware itself needs
// Postgres (it is one transaction with the key row), so it is covered by the http package's integration
// tests; here "the same request again" is the PUT-style replay: the same result and no second event.

const svcZoneID = "WH1-STOR-AMB"

var svcCodes = []string{"WH1-STOR-AMB-A07-01-01-A", "WH1-STOR-AMB-A07-01-02-A", "WH1-STOR-AMB-A07-02-01-B", "WH1-STOR-AMB-A99-01-01-A"}

type svcSlot struct {
	status shared.Status
	unit   shared.HandlingUnit
}

// svcEvent is what the model says one published CloudEvent carries.
type svcEvent struct{ entity, name, subject string }

func (e svcEvent) ceType() string {
	return "com.warehouse.wms.facility-layout." + e.entity + "." + e.name
}

type svcModel struct {
	slots       map[string]*svcSlot
	role        site.Role
	origin      bool
	destination bool
	revision    int64
	mode        shared.TrafficMode
}

type svcApp struct {
	publisher    *events.BufferedPublisher
	registerSlot *usecases.RegisterLocationSlot
	take         *usecases.TakeLocationOutOfService
	giveBack     *usecases.ReturnLocationToService
	decommission *usecases.DecommissionLocationSlot
	declareUnit  *usecases.DeclareLocationHandlingUnit
	capability   *usecases.ChangeSiteTransferCapability
	role         *usecases.ChangeSiteRole
	trafficMode  *usecases.DeclareZoneTrafficMode
}

type svcHarness struct {
	app    svcApp
	m      svcModel
	seen   int
	ids    int
	replay func(*rapid.T)
	cov    *modelCoverage
}

func newSvcHarness(t *rapid.T, cov *modelCoverage) *svcHarness {
	ctx := context.Background()
	sites, zones, aisles, slots := memory.NewSiteRepo(), memory.NewZoneRepo(), memory.NewAisleRepo(), memory.NewSlotRepo()
	types, rules, glns := memory.NewLocationTypeRepo(), memory.NewPlacementRuleRepo(), memory.NewGLNRegistry()
	pub, clock := events.NewBufferedPublisher(), memory.NewFixedClock(fixedNow)
	h := &svcHarness{cov: cov, m: svcModel{slots: map[string]*svcSlot{}, role: site.RoleUnspecified, mode: shared.TrafficModePedestrian}}
	h.app = svcApp{
		publisher: pub,
		registerSlot: &usecases.RegisterLocationSlot{Sites: sites, Zones: zones, Aisles: aisles, Slots: slots, LocationTypes: types,
			Rules: rules, Events: pub, Clock: clock, GLNs: glns},
		take:         &usecases.TakeLocationOutOfService{Slots: slots, Events: pub, Clock: clock},
		giveBack:     &usecases.ReturnLocationToService{Slots: slots, Events: pub, Clock: clock},
		decommission: &usecases.DecommissionLocationSlot{Slots: slots, Events: pub, Clock: clock},
		declareUnit:  &usecases.DeclareLocationHandlingUnit{Slots: slots, Events: pub, Clock: clock},
		capability:   &usecases.ChangeSiteTransferCapability{Sites: sites, Events: pub, Clock: clock},
		role:         &usecases.ChangeSiteRole{Sites: sites, Events: pub, Clock: clock},
		trafficMode:  &usecases.DeclareZoneTrafficMode{Zones: zones, Events: pub, Clock: clock},
	}
	capacity, _ := shared.NewCapacity(1200, 2.4)
	_, err1 := (&usecases.RegisterSite{Sites: sites, Events: pub, Clock: clock, GLNs: glns}).Execute(ctx, "WH1", "Fulfilment Centre One", site.RoleUnspecified)
	_, err2 := (&usecases.RegisterZone{Sites: sites, Zones: zones, Events: pub, Clock: clock, GLNs: glns}).Execute(ctx, "WH1", "STOR", "AMB", shared.Ambient, false, nil, nil)
	_, err3 := (&usecases.RegisterAisle{Zones: zones, Aisles: aisles, Events: pub, Clock: clock}).Execute(ctx, svcZoneID, "A07", 7, shared.TwoWay)
	_, err4 := (&usecases.RegisterLocationType{LocationTypes: types, Events: pub, Clock: clock}).Execute(ctx, placement.PalletRack, placement.Storage, capacity)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	h.expectEvents(t, "seed",
		svcEvent{"site", "SiteRegistered", "WH1"}, svcEvent{"zone", "ZoneRegistered", svcZoneID},
		svcEvent{"aisle", "AisleRegistered", svcZoneID + "-A07"}, svcEvent{"locationtype", "LocationTypeRegistered", placement.PalletRack})
	return h
}

// expectEvents checks that exactly the predicted events were published since the last call, each encoded by
// the real Kafka encoder into a CloudEvents 1.0 envelope with the predicted type, subject and id.
func (h *svcHarness) expectEvents(t *rapid.T, op string, want ...svcEvent) {
	all := h.app.publisher.Events()
	fresh := all[h.seen:]
	h.seen = len(all)
	if len(fresh) != len(want) {
		t.Fatalf("%s: published %d events, the model predicts %d (%v)", op, len(fresh), len(want), want)
	}
	enc := &kafka.Publisher{}
	for i, ev := range fresh {
		h.ids++
		id := fmt.Sprintf("model-%d", h.ids)
		wire, err := enc.Encode(context.Background(), ev, id)
		if err != nil {
			t.Fatalf("%s: encode %s: %v", op, ev.EventName(), err)
		}
		ce, err := cloudevents.Decode(wire.Value)
		if err != nil {
			t.Fatalf("%s: the wire form of %s is not a CloudEvent: %v", op, ev.EventName(), err)
		}
		if ce.SpecVersion() != "1.0" || ce.Type() != want[i].ceType() || ce.Subject() != want[i].subject || ce.ID() != id {
			t.Fatalf("%s: event %d is %s/%s/%s (spec %s), want %s/%s/%s", op, i, ce.Type(), ce.Subject(), ce.ID(), ce.SpecVersion(), want[i].ceType(), want[i].subject, id)
		}
	}
}

// outcome compares the use case's error with the model's prediction and counts the outcome.
func (h *svcHarness) outcome(t *rapid.T, op string, got, want error) bool {
	switch {
	case want != nil && !errors.Is(got, want):
		t.Fatalf("%s: got %v, want %v", op, got, want)
	case want == nil && got != nil:
		t.Fatalf("%s: refused with %v, the model accepts it", op, got)
	case want != nil:
		h.cov.action(op + "/refused")
		h.expectEvents(t, op)
		return false
	}
	h.cov.action(op + "/ok")
	return true
}

// drawCode is anchored: three times in four it names a slot the model already holds (in a fixed order), so
// the deeper lifecycle states are reached; otherwise any code, including one whose aisle does not exist.
func (h *svcHarness) drawCode(t *rapid.T) (shared.LocationCode, string) {
	var held []string
	for _, c := range svcCodes {
		if h.m.slots[c] != nil {
			held = append(held, c)
		}
	}
	raw := rapid.SampledFrom(svcCodes).Draw(t, "code")
	if len(held) > 0 && rapid.IntRange(0, 3).Draw(t, "anchored") > 0 {
		raw = rapid.SampledFrom(held).Draw(t, "heldCode")
	}
	code, err := shared.ParseLocationCode(raw)
	if err != nil {
		t.Fatalf("code %q: %v", raw, err)
	}
	return code, raw
}

// slotRefusal is the documented answer for a command on a slot that is missing or retired, nil otherwise.
func (h *svcHarness) slotRefusal(raw string) error {
	s := h.m.slots[raw]
	switch {
	case s == nil:
		return usecases.ErrLocationSlotNotFound
	case s.status == shared.Decommissioned:
		return slot.ErrSlotDecommissioned
	}
	return nil
}

func (h *svcHarness) register(t *rapid.T) {
	code, raw := h.drawCode(t)
	var want error
	switch {
	case h.m.slots[raw] != nil:
		want = usecases.ErrDuplicateLocationCode
	case code.Aisle() != "A07":
		want = usecases.ErrAisleNotFound
	}
	got, err := h.app.registerSlot.Execute(context.Background(), code, placement.PalletRack, shared.Capacity{}, "", nil)
	if !h.outcome(t, "RegisterLocationSlot", err, want) {
		return
	}
	if got.Code().String() != raw || got.Status() != shared.Active {
		t.Fatalf("registered %s %s, want %s Active", got.Code(), got.Status(), raw)
	}
	h.m.slots[raw] = &svcSlot{status: shared.Active}
	h.expectEvents(t, "RegisterLocationSlot", svcEvent{"locationslot", "LocationSlotRegistered", raw})
}

func (h *svcHarness) takeOutOfService(t *rapid.T) {
	code, raw := h.drawCode(t)
	reason := rapid.SampledFrom([]string{"REPAIR", "INSPECTION", "", "broken"}).Draw(t, "reason")
	var want error
	if reason != "REPAIR" && reason != "INSPECTION" {
		want = shared.ErrUnknownOutOfServiceReason
	} else if want = h.slotRefusal(raw); want == nil && h.m.slots[raw].status == shared.UnderMaintenance {
		want = slot.ErrAlreadyOutOfService
	}
	got, err := h.app.take.Execute(context.Background(), code, reason, nil)
	if !h.outcome(t, "TakeLocationOutOfService", err, want) {
		return
	}
	if period, out := got.OutOfService(); !out || string(period.Reason) != reason || !period.Since.Equal(fixedNow) {
		t.Fatalf("taken out of service: %+v, %v", period, out)
	}
	h.m.slots[raw].status = shared.UnderMaintenance
	h.expectEvents(t, "TakeLocationOutOfService", svcEvent{"locationslot", "LocationSlotTakenOutOfService", raw})
}

func (h *svcHarness) returnToService(t *rapid.T) {
	code, raw := h.drawCode(t)
	want := h.slotRefusal(raw)
	if want == nil && h.m.slots[raw].status == shared.Active {
		want = slot.ErrNotOutOfService
	}
	got, err := h.app.giveBack.Execute(context.Background(), code)
	if !h.outcome(t, "ReturnLocationToService", err, want) {
		return
	}
	if got.Status() != shared.Active {
		t.Fatalf("returned to service but %s", got.Status())
	}
	h.m.slots[raw].status = shared.Active
	h.expectEvents(t, "ReturnLocationToService", svcEvent{"locationslot", "LocationSlotReturnedToService", raw})
}

func (h *svcHarness) decommissionSlot(t *rapid.T) {
	code, raw := h.drawCode(t)
	want := h.slotRefusal(raw)
	if errors.Is(want, slot.ErrSlotDecommissioned) {
		want = slot.ErrAlreadyDecommissioned
	}
	if !h.outcome(t, "DecommissionLocationSlot", h.app.decommission.Execute(context.Background(), code), want) {
		return
	}
	h.m.slots[raw].status = shared.Decommissioned
	h.expectEvents(t, "DecommissionLocationSlot", svcEvent{"locationslot", "LocationSlotDecommissioned", raw})
}

// declareUnit is NOT idempotent at the use case: every accepted declaration is announced, also a repeat.
func (h *svcHarness) declareUnit(t *rapid.T) {
	code, raw := h.drawCode(t)
	unit := rapid.SampledFrom([]string{"EACH", "PALLET", "", "BOX"}).Draw(t, "unit")
	var want error
	if unit != "EACH" && unit != "PALLET" {
		want = shared.ErrUnknownHandlingUnit
	} else {
		want = h.slotRefusal(raw)
	}
	got, err := h.app.declareUnit.Execute(context.Background(), code, unit)
	if !h.outcome(t, "DeclareLocationHandlingUnit", err, want) {
		return
	}
	if string(got.HandlingUnit()) != unit {
		t.Fatalf("declared %q, slot holds %q", unit, got.HandlingUnit())
	}
	h.m.slots[raw].unit = shared.HandlingUnit(unit)
	h.expectEvents(t, "DeclareLocationHandlingUnit", svcEvent{"locationslot", "LocationSlotHandlingUnitDeclared", raw})
}

func (h *svcHarness) changeCapability(t *rapid.T) {
	origin, destination := rapid.Bool().Draw(t, "origin"), rapid.Bool().Draw(t, "destination")
	h.runCapability(t, origin, destination)
	h.replay = func(t *rapid.T) { h.runCapability(t, origin, destination) }
}

func (h *svcHarness) runCapability(t *rapid.T, origin, destination bool) {
	changed := h.m.revision == 0 || origin != h.m.origin || destination != h.m.destination
	got, err := h.app.capability.Execute(context.Background(), "WH1", site.NewTransferCapability(origin, destination))
	if err != nil {
		t.Fatalf("ChangeSiteTransferCapability: %v", err)
	}
	if changed {
		h.m.origin, h.m.destination, h.m.revision = origin, destination, h.m.revision+1
	}
	c := got.TransferCapability()
	if c.OriginEnabled() != h.m.origin || c.DestinationEnabled() != h.m.destination || got.CapabilityRevision() != h.m.revision {
		t.Fatalf("site capability %v/%v rev %d, model %v/%v rev %d", c.OriginEnabled(), c.DestinationEnabled(), got.CapabilityRevision(), h.m.origin, h.m.destination, h.m.revision)
	}
	if !changed {
		h.cov.action("ChangeSiteTransferCapability/replay")
		h.expectEvents(t, "ChangeSiteTransferCapability replay")
		return
	}
	h.cov.action("ChangeSiteTransferCapability/ok")
	h.expectEvents(t, "ChangeSiteTransferCapability", svcEvent{"site", "SiteCapabilityChanged", "WH1"})
}

func (h *svcHarness) changeRole(t *rapid.T) {
	r := rapid.SampledFrom([]site.Role{site.RoleMicroFC, site.RoleReturnsCenter, site.RoleUnspecified, "nope"}).Draw(t, "role")
	h.runRole(t, r)
	h.replay = func(t *rapid.T) { h.runRole(t, r) }
}

func (h *svcHarness) runRole(t *rapid.T, r site.Role) {
	var want error
	if r == site.RoleUnspecified || r == "nope" {
		want = site.ErrInvalidSiteRole
	}
	got, err := h.app.role.Execute(context.Background(), "WH1", r)
	if !h.outcome(t, "ChangeSiteRole", err, want) {
		return
	}
	if got.Role() != r {
		t.Fatalf("site role %q after changing to %q", got.Role(), r)
	}
	if r == h.m.role {
		h.cov.action("ChangeSiteRole/replay")
		h.expectEvents(t, "ChangeSiteRole replay")
		return
	}
	h.m.role = r
	h.expectEvents(t, "ChangeSiteRole", svcEvent{"site", "SiteRoleChanged", "WH1"})
}

func (h *svcHarness) declareMode(t *rapid.T) {
	m := rapid.SampledFrom([]string{"ROBOT_ONLY", "SHARED", "PEDESTRIAN", "", "robot_only"}).Draw(t, "mode")
	h.runMode(t, m)
	h.replay = func(t *rapid.T) { h.runMode(t, m) }
}

func (h *svcHarness) runMode(t *rapid.T, m string) {
	var want error
	if m != "ROBOT_ONLY" && m != "SHARED" && m != "PEDESTRIAN" {
		want = shared.ErrUnknownTrafficMode
	}
	got, err := h.app.trafficMode.Execute(context.Background(), svcZoneID, m)
	if !h.outcome(t, "DeclareZoneTrafficMode", err, want) {
		return
	}
	if string(got.TrafficMode()) != m {
		t.Fatalf("zone mode %q after declaring %q", got.TrafficMode(), m)
	}
	if shared.TrafficMode(m) == h.m.mode {
		h.cov.action("DeclareZoneTrafficMode/replay")
		h.expectEvents(t, "DeclareZoneTrafficMode replay")
		return
	}
	h.m.mode = shared.TrafficMode(m)
	h.expectEvents(t, "DeclareZoneTrafficMode", svcEvent{"zone", "ZoneTrafficModeDeclared", svcZoneID})
}

// replayLast sends the last PUT-style command again, byte for byte: the same answer and no second event.
func (h *svcHarness) replayLast(t *rapid.T) {
	if h.replay == nil {
		h.cov.action("replay/none")
		return
	}
	h.replay(t)
	h.cov.action("replay/sent")
}

// check reads every slot back through GetLocationSlot's port and compares it with the model.
func (h *svcHarness) check(t *rapid.T) {
	for _, raw := range svcCodes {
		code, _ := shared.ParseLocationCode(raw)
		got, err := h.app.take.Slots.FindByCode(context.Background(), code)
		if err != nil {
			t.Fatalf("FindByCode(%s): %v", raw, err)
		}
		want := h.m.slots[raw]
		if (got == nil) != (want == nil) {
			t.Fatalf("slot %s stored = %v, model has it = %v", raw, got != nil, want != nil)
		}
		if want == nil {
			continue
		}
		if got.Status() != want.status || got.HandlingUnit() != want.unit {
			t.Fatalf("slot %s is %s/%q, model %s/%q", raw, got.Status(), got.HandlingUnit(), want.status, want.unit)
		}
		h.cov.state("slot-" + string(want.status))
	}
	if h.m.mode != shared.TrafficModePedestrian {
		h.cov.state("zone-mode-changed")
	}
	if h.m.role != site.RoleUnspecified {
		h.cov.state("site-classified")
	}
}

// runServiceModel uses an explicit 5-80 step loop with a weighted menu (lifecycle commands more often than
// the PUT-style ones) instead of t.Repeat: uniformly, a slot is rarely taken out of service AND returned in
// one run, and the coverage test below would flake at the default check count.
func runServiceModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newSvcHarness(t, cov)
		actions := map[string]func(*rapid.T){
			"RegisterLocationSlot":         h.register,
			"TakeLocationOutOfService":     h.takeOutOfService,
			"ReturnLocationToService":      h.returnToService,
			"DecommissionLocationSlot":     h.decommissionSlot,
			"DeclareLocationHandlingUnit":  h.declareUnit,
			"ChangeSiteTransferCapability": h.changeCapability,
			"ChangeSiteRole":               h.changeRole,
			"DeclareZoneTrafficMode":       h.declareMode,
			"replay":                       h.replayLast,
		}
		menu := []string{
			"RegisterLocationSlot", "RegisterLocationSlot", "TakeLocationOutOfService", "TakeLocationOutOfService",
			"TakeLocationOutOfService", "ReturnLocationToService", "ReturnLocationToService", "ReturnLocationToService",
			"DecommissionLocationSlot", "DeclareLocationHandlingUnit", "DeclareLocationHandlingUnit",
			"ChangeSiteTransferCapability", "ChangeSiteRole", "DeclareZoneTrafficMode", "replay",
		}
		h.check(t)
		steps := rapid.IntRange(5, 80).Draw(t, "steps")
		for i := 0; i < steps; i++ {
			actions[rapid.SampledFrom(menu).Draw(t, "action")](t)
			h.check(t)
		}
	})
}

// TestServiceModelProp: any sequence of the location-lifecycle and PUT-style use cases, run over the
// in-memory adapters, matches an independent model: each command answers the documented refusal (missing
// slot, unknown chain, duplicate code, retired slot, wrong lifecycle state, unknown value) and then publishes
// nothing; an accepted command stores the predicted state and publishes exactly one event whose CloudEvents
// 1.0 wire form (the real Kafka encoder) carries the predicted type and subject; and a replayed capability,
// role or traffic-mode request answers the same state and publishes no second event.
func TestServiceModelProp(t *testing.T) {
	runServiceModel(t, nil)
}

// TestServiceModelPropCoverage: at rapid's default check count every use case runs accepted and refused,
// every PUT-style replay is exercised, and every slot lifecycle state is reached.
func TestServiceModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runServiceModel(t, cov)
	var actions []string
	for _, a := range []string{"RegisterLocationSlot", "TakeLocationOutOfService", "ReturnLocationToService", "DecommissionLocationSlot", "DeclareLocationHandlingUnit", "ChangeSiteRole", "DeclareZoneTrafficMode"} {
		actions = append(actions, a+"/ok", a+"/refused")
	}
	actions = append(actions, "ChangeSiteTransferCapability/ok", "ChangeSiteTransferCapability/replay", "ChangeSiteRole/replay", "DeclareZoneTrafficMode/replay", "replay/sent")
	cov.require(t, actions, []string{"slot-Active", "slot-UnderMaintenance", "slot-Decommissioned", "zone-mode-changed", "site-classified"})
}
