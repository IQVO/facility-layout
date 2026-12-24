package site_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
)

// siteModel is what a Site must look like after any sequence of commands, from ADR-0035 (transfer capability
// and its revision), ADR-0037 (role), ADR-0041 (capability heartbeat) and ADR-0045 (GLN), not from site.go.
type siteModel struct {
	role        site.Role
	gln         shared.GLN
	retired     bool
	origin      bool
	destination bool
	revision    int64
	heartbeatAt time.Time
}

// siteView is every observable of a Site, flattened for reflect.DeepEqual.
type siteView struct {
	Code, Name  string
	Role        site.Role
	GLN         shared.GLN
	Status      shared.Status
	Active      bool
	Origin      bool
	Destination bool
	Revision    int64
	HeartbeatAt time.Time
	Version     int
}

func viewOfSite(s *site.Site) siteView {
	c := s.TransferCapability()
	return siteView{
		Code: s.Code(), Name: s.Name(), Role: s.Role(), GLN: s.GLN(), Status: s.Status(), Active: s.IsActive(),
		Origin: c.OriginEnabled(), Destination: c.DestinationEnabled(), Revision: s.CapabilityRevision(),
		HeartbeatAt: s.CapabilityHeartbeatAt(), Version: s.Version(),
	}
}

// modelAssignableRoles is ADR-0037's role list, written out here rather than read from the package.
var modelAssignableRoles = []site.Role{
	"ROBOTICS_SORTABLE_FC", "NON_SORTABLE_FC", "TRADITIONAL_SORTABLE_FC", "SUB_SAME_DAY_FC", "FRESH_GROCERY_FC",
	"XL_FC", "SOFT_LINES_SORTABLE_FC", "MICRO_FC", "SIMULATED_FC", "INBOUND_CROSS_DOCK", "NATIONAL_INBOUND_CROSS_DOCK",
	"RETURNS_CENTER", "SORTATION_CENTER", "DELIVERY_STATION", "AIR_HUB_GATEWAY",
}

// siteRoleDraws is every assignable role, UNSPECIFIED, and values that are not roles at all.
func siteRoleDraws() []site.Role {
	out := append([]site.Role{"UNSPECIFIED"}, modelAssignableRoles...)
	return append(out, "", "micro_fc", "WAREHOUSE", " MICRO_FC")
}

func assignableRole(r site.Role) bool {
	for _, k := range modelAssignableRoles {
		if k == r {
			return true
		}
	}
	return false
}

func knownRole(r site.Role) bool { return r == "UNSPECIFIED" || assignableRole(r) }

type siteHarness struct {
	s      *site.Site
	m      siteModel
	now    time.Time
	maxRev int64
	cov    *modelCoverage
}

func newSiteHarness(t *rapid.T, cov *modelCoverage) *siteHarness {
	role := rapid.SampledFrom(siteRoleDraws()[:len(modelAssignableRoles)+1]).Draw(t, "initialRole")
	s, err := site.NewSiteWithRole("WH1", "Fulfilment Centre One", role)
	if err != nil {
		t.Fatalf("NewSiteWithRole(%q): %v", role, err)
	}
	return &siteHarness{s: s, m: siteModel{role: role}, now: time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC), cov: cov}
}

// expect compares the error with the model's predicted refusal; a refusal must leave the site as it was.
func (h *siteHarness) expect(t *rapid.T, op string, got, want error, before siteView) bool {
	switch {
	case want != nil && !errors.Is(got, want):
		t.Fatalf("%s: got %v, want %v", op, got, want)
	case want == nil && got != nil:
		t.Fatalf("%s: refused with %v, the model accepts it", op, got)
	case want != nil:
		h.cov.action(op + "/refused")
		if after := viewOfSite(h.s); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: refused, but the site changed\nbefore %+v\nafter  %+v", op, before, after)
		}
		return false
	}
	return true
}

func (h *siteHarness) frozen() error {
	if h.m.retired {
		return site.ErrSiteDecommissioned
	}
	return nil
}

func (h *siteHarness) assignGLN(t *rapid.T) {
	gln := rapid.SampledFrom([]shared.GLN{"4006381333931", "0614141000012", "4006381333932", "123", ""}).Draw(t, "gln")
	want := h.frozen()
	if want == nil && gln != "4006381333931" && gln != "0614141000012" {
		want = shared.ErrInvalidGLN
	}
	before := viewOfSite(h.s)
	if h.expect(t, "AssignGLN", h.s.AssignGLN(gln), want, before) {
		h.cov.action("AssignGLN/ok")
		h.m.gln = gln
	}
}

func (h *siteHarness) changeTransferCapability(t *rapid.T) {
	origin, destination := rapid.Bool().Draw(t, "origin"), rapid.Bool().Draw(t, "destination")
	before := viewOfSite(h.s)
	changed, err := h.s.ChangeTransferCapability(site.NewTransferCapability(origin, destination))
	if !h.expect(t, "ChangeTransferCapability", err, h.frozen(), before) {
		if changed {
			t.Fatalf("a refused capability change reported a change")
		}
		return
	}
	// The first snapshot is always a change; afterwards only a different snapshot is.
	want := h.m.revision == 0 || origin != h.m.origin || destination != h.m.destination
	if changed != want {
		t.Fatalf("ChangeTransferCapability(%v,%v) changed=%v, the model says %v (revision %d, holds %v,%v)", origin, destination, changed, want, h.m.revision, h.m.origin, h.m.destination)
	}
	if !want {
		h.cov.action("ChangeTransferCapability/noop")
		if after := viewOfSite(h.s); !reflect.DeepEqual(before, after) {
			t.Fatalf("an identical snapshot changed the site\nbefore %+v\nafter  %+v", before, after)
		}
		return
	}
	h.cov.action("ChangeTransferCapability/ok")
	h.m.origin, h.m.destination = origin, destination
	h.m.revision++
}

func (h *siteHarness) changeRole(t *rapid.T) {
	r := rapid.SampledFrom(siteRoleDraws()).Draw(t, "role")
	want := h.frozen()
	if want == nil && !assignableRole(r) {
		want = site.ErrInvalidSiteRole
	}
	before := viewOfSite(h.s)
	previous, changed, err := h.s.ChangeRole(r)
	if previous != h.m.role {
		t.Fatalf("ChangeRole(%q) answered previous %q, the site held %q", r, previous, h.m.role)
	}
	if !h.expect(t, "ChangeRole", err, want, before) {
		if changed {
			t.Fatalf("a refused role change reported a change")
		}
		return
	}
	if changed != (r != h.m.role) {
		t.Fatalf("ChangeRole(%q) changed=%v while holding %q", r, changed, h.m.role)
	}
	if !changed {
		h.cov.action("ChangeRole/noop")
		return
	}
	h.cov.action("ChangeRole/ok")
	h.m.role = r
}

func (h *siteHarness) decommission(t *rapid.T) {
	var want error
	if h.m.retired {
		want = site.ErrAlreadyDecommissioned
	}
	before := viewOfSite(h.s)
	if h.expect(t, "Decommission", h.s.Decommission(), want, before) {
		h.cov.action("Decommission/ok")
		h.m.retired = true
	}
}

// heartbeat draws intervals on the same 30-minute grid as the clock, and sometimes exactly the time since the
// last heartbeat (an anchored draw), so the ">= interval" boundary is exercised.
func (h *siteHarness) heartbeat(t *rapid.T) {
	interval := time.Duration(rapid.IntRange(-1, 3).Draw(t, "intervalSteps")) * 30 * time.Minute
	if elapsed := h.now.Sub(h.m.heartbeatAt); !h.m.heartbeatAt.IsZero() && elapsed > 0 && rapid.Bool().Draw(t, "anchored") {
		interval = elapsed
	}
	due := interval > 0 && !h.m.retired && h.m.revision > 0 &&
		(h.m.heartbeatAt.IsZero() || !h.now.Before(h.m.heartbeatAt.Add(interval)))
	if got := h.s.HeartbeatDue(h.now, interval); got != due {
		t.Fatalf("HeartbeatDue(%v, %v) = %v, the model says %v (%+v)", h.now, interval, got, due, h.m)
	}
	before := viewOfSite(h.s)
	if got := h.s.HeartbeatTransferCapability(h.now, interval); got != due {
		t.Fatalf("HeartbeatTransferCapability(%v, %v) = %v, the model says %v", h.now, interval, got, due)
	}
	if !due {
		h.cov.action("Heartbeat/noop")
		if after := viewOfSite(h.s); !reflect.DeepEqual(before, after) {
			t.Fatalf("a heartbeat that was not due changed the site\nbefore %+v\nafter  %+v", before, after)
		}
		return
	}
	if h.m.heartbeatAt.IsZero() {
		h.cov.action("Heartbeat/first")
	} else {
		h.cov.action("Heartbeat/again")
		if !h.now.After(h.m.heartbeatAt.Add(interval)) {
			h.cov.state("heartbeat-exactly-due")
		}
	}
	h.m.revision++
	h.m.heartbeatAt = h.now
}

func (h *siteHarness) advance(t *rapid.T) {
	h.now = h.now.Add(time.Duration(rapid.IntRange(0, 3).Draw(t, "advanceSteps")) * 30 * time.Minute)
}

func (h *siteHarness) wantView() siteView {
	status := shared.Active
	if h.m.retired {
		status = shared.Decommissioned
	}
	return siteView{
		Code: "WH1", Name: "Fulfilment Centre One", Role: h.m.role, GLN: h.m.gln, Status: status, Active: !h.m.retired,
		Origin: h.m.origin, Destination: h.m.destination, Revision: h.m.revision, HeartbeatAt: h.m.heartbeatAt,
	}
}

// check is the invariant: the site matches the model, the capability revision never goes back, and
// RehydrateSite of what a repository stores gives the same site.
func (h *siteHarness) check(t *rapid.T) {
	got := viewOfSite(h.s)
	if want := h.wantView(); !reflect.DeepEqual(got, want) {
		t.Fatalf("site differs from the model\ngot  %+v\nwant %+v", got, want)
	}
	if got.Revision < h.maxRev {
		t.Fatalf("capability revision went back from %d to %d", h.maxRev, got.Revision)
	}
	h.maxRev = got.Revision
	s := h.s
	restored := site.RehydrateSite(s.Code(), s.Name(), s.Role(), s.Status(), s.TransferCapability(), s.CapabilityRevision(), s.Version(),
		site.PersistedGLN(s.GLN()), site.CapabilityHeartbeatAt(s.CapabilityHeartbeatAt()))
	if back := viewOfSite(restored); !reflect.DeepEqual(back, got) {
		t.Fatalf("RehydrateSite(stored site) differs\nsite     %+v\nrestored %+v", got, back)
	}
	h.cov.state(string(got.Status))
	if got.Role != site.RoleUnspecified {
		h.cov.state("classified")
	}
	if got.Revision > 1 {
		h.cov.state("revised")
	}
	if !got.HeartbeatAt.IsZero() {
		h.cov.state("heartbeat-raised")
	}
}

// runSiteModel uses an explicit 5-80 step loop with a weighted menu instead of t.Repeat: with a uniform
// menu Decommission (one step, terminal) ends most runs before a second heartbeat can fall due, so the
// coverage test below would miss the "heartbeat again" and "exactly due" cases at the default check count.
func runSiteModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newSiteHarness(t, cov)
		h.check(t)
		actions := map[string]func(*rapid.T){
			"AssignGLN":                h.assignGLN,
			"ChangeTransferCapability": h.changeTransferCapability,
			"ChangeRole":               h.changeRole,
			"Decommission":             h.decommission,
			"Heartbeat":                h.heartbeat,
			"advance":                  h.advance,
		}
		menu := []string{
			"AssignGLN", "AssignGLN", "ChangeTransferCapability", "ChangeTransferCapability", "ChangeTransferCapability",
			"ChangeRole", "ChangeRole", "ChangeRole", "Decommission", "Heartbeat", "Heartbeat", "Heartbeat", "Heartbeat",
			"Heartbeat", "Heartbeat", "advance", "advance", "advance", "advance", "advance",
		}
		steps := rapid.IntRange(5, 80).Draw(t, "steps")
		for i := 0; i < steps; i++ {
			actions[rapid.SampledFrom(menu).Draw(t, "action")](t)
			h.check(t)
		}
	})
}

// TestSiteModelProp: any sequence of Site commands, legal and illegal, matches an independent model: a
// decommissioned site refuses every change with ErrSiteDecommissioned and changes nothing; the first capability
// snapshot and every different one advance the revision by one, an identical one is a no-op; a role change
// answers the role it replaced, refuses UNSPECIFIED and non-roles, and is a no-op for the current role; a
// heartbeat is due exactly when the interval is positive, the site active, a snapshot published and the last
// heartbeat at least interval old, and only then advances the revision; the revision never goes back; and
// RehydrateSite of the stored site equals the site.
func TestSiteModelProp(t *testing.T) {
	runSiteModel(t, nil)
}

// TestSiteModelPropCoverage: at rapid's default check count every command runs accepted, refused and as a
// no-op, and every state of interest is reached (retired, classified, revised, heartbeat raised, a heartbeat
// due exactly at the interval).
func TestSiteModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runSiteModel(t, cov)
	cov.require(t,
		[]string{
			"AssignGLN/ok", "AssignGLN/refused", "ChangeTransferCapability/ok", "ChangeTransferCapability/noop",
			"ChangeTransferCapability/refused", "ChangeRole/ok", "ChangeRole/noop", "ChangeRole/refused",
			"Decommission/ok", "Decommission/refused", "Heartbeat/first", "Heartbeat/again", "Heartbeat/noop",
		},
		[]string{"Active", "Decommissioned", "classified", "revised", "heartbeat-raised", "heartbeat-exactly-due"})
}

// TestNewSiteValidationProp: NewSiteWithRole accepts exactly a non-empty code of [A-Z0-9] (the ends of both
// ranges included, their ASCII neighbours refused), a non-empty name and a known role (UNSPECIFIED included),
// in that check order, and builds an Active site with no capability, revision 0 and version 0. ParseRole
// accepts exactly the known roles, unchanged.
func TestNewSiteValidationProp(t *testing.T) {
	// Three runes in four come from [A-Z0-9] (both ends of each range always among them), the rest are
	// their ASCII neighbours and other refused characters, so accepted codes are common at 100 checks.
	validRune, invalidRune := rapid.SampledFrom([]rune("AZ09MQ5")), rapid.SampledFrom([]rune("@[/:a- \u00c9"))
	alphabet := rapid.OneOf(validRune, validRune, validRune, invalidRune)
	rapid.Check(t, func(t *rapid.T) {
		runes := rapid.SliceOfN(alphabet, 0, 4).Draw(t, "code")
		code := string(runes)
		name := rapid.SampledFrom([]string{"", "Site", " "}).Draw(t, "name")
		role := rapid.SampledFrom(siteRoleDraws()).Draw(t, "role")
		want := predictNewSite(code, name, role)
		s, err := site.NewSiteWithRole(code, name, role)
		if want != nil {
			if !errors.Is(err, want) || s != nil {
				t.Fatalf("NewSiteWithRole(%q, %q, %q) = %v, %v; want %v", code, name, role, s, err, want)
			}
		} else {
			wantView := siteView{Code: code, Name: name, Role: role, Status: shared.Active, Active: true}
			if err != nil || !reflect.DeepEqual(viewOfSite(s), wantView) {
				t.Fatalf("NewSiteWithRole(%q, %q, %q): %v, %+v", code, name, role, err, s)
			}
		}
		if roles := site.Roles(); !reflect.DeepEqual(roles, siteRoleDraws()[:len(modelAssignableRoles)+1]) {
			t.Fatalf("Roles() = %v, want UNSPECIFIED then the ADR-0037 roles in display order", roles)
		}
		parsed, perr := site.ParseRole(string(role))
		if known := knownRole(role); known != (perr == nil) || (known && parsed != role) || (!known && !errors.Is(perr, site.ErrInvalidSiteRole)) {
			t.Fatalf("ParseRole(%q) = %q, %v", role, parsed, perr)
		}
	})
}

func predictNewSite(code, name string, role site.Role) error {
	if code == "" {
		return site.ErrEmptySiteCode
	}
	for _, r := range code {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", r) {
			return site.ErrInvalidSiteCode
		}
	}
	if name == "" {
		return site.ErrEmptySiteName
	}
	if !knownRole(role) {
		return site.ErrInvalidSiteRole
	}
	return nil
}
