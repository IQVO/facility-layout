package aisle_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// --- Aisle ---------------------------------------------------------------------------------------------

type aisleView struct {
	ID, Zone, Code string
	Hint           int
	Direction      shared.Direction
	Status         shared.Status
	Active         bool
	Centreline     shared.Segment
	Profile        string
}

func viewOfAisle(a *aisle.Aisle) aisleView {
	return aisleView{
		ID: a.ID(), Zone: a.ZoneID(), Code: a.AisleCode(), Hint: a.SequenceHint(), Direction: a.Direction(),
		Status: a.Status(), Active: a.IsActive(), Centreline: a.Centreline(), Profile: fmt.Sprintf("%v", a.AccessProfile()),
	}
}

// aisleHarness drives one Aisle against a model of ADR-0005 (one-way retirement) and ADR-0017 (an optional
// centreline, frozen once the aisle is retired).
type aisleHarness struct {
	a          *aisle.Aisle
	fixed      aisleView
	retired    bool
	centreline shared.Segment
	profile    aisle.AccessProfile
	cov        *modelCoverage
}

// declareProfile drives DeclareAccessProfile (ADR-0054) against the model: a retired aisle refuses with
// ErrAisleDecommissioned and keeps its profile; otherwise the profile is replaced, changed reports a real
// difference, and an empty profile clears.
func (h *aisleHarness) declareProfile(t *rapid.T) {
	p := aisle.AccessProfile{}
	if rapid.IntRange(0, 3).Draw(t, "profileKind") > 0 {
		p.Default = shared.AccessClass(rapid.SampledFrom(append([]string{""}, accessClassLiterals...)).Draw(t, "profileDefault"))
		if rapid.Bool().Draw(t, "profileLevels") {
			p.Levels = levels("01", rapid.SampledFrom(accessClassLiterals).Draw(t, "level01"), "06", rapid.SampledFrom(accessClassLiterals).Draw(t, "level06"))
		}
	}
	changed, err := h.a.DeclareAccessProfile(p)
	if h.retired {
		if !errors.Is(err, aisle.ErrAisleDecommissioned) || changed {
			t.Fatalf("DeclareAccessProfile on a retired aisle: %v, %v", changed, err)
		}
		h.cov.action("DeclareAccessProfile/refused")
		return
	}
	if err != nil || changed == h.profile.Equal(p) {
		t.Fatalf("DeclareAccessProfile(%+v) = %v, %v; model held %+v", p, changed, err, h.profile)
	}
	h.cov.action("DeclareAccessProfile/ok")
	h.profile = p
}

func propSegment(t *rapid.T, label string) shared.Segment {
	x := float64(rapid.IntRange(0, 40).Draw(t, label+"X"))
	start, _ := shared.NewPoint3D(x, 0, 0)
	end, _ := shared.NewPoint3D(x, float64(rapid.IntRange(1, 60).Draw(t, label+"Len")), 0)
	seg, err := shared.NewSegment(start, end)
	if err != nil {
		t.Fatalf("segment: %v", err)
	}
	return seg
}

func (h *aisleHarness) setCentreline(t *rapid.T) {
	var seg shared.Segment
	if rapid.IntRange(0, 3).Draw(t, "realSegment") > 0 {
		seg = propSegment(t, "centreline")
	}
	before := viewOfAisle(h.a)
	err := h.a.SetCentreline(seg)
	switch {
	case h.retired:
		if !errors.Is(err, aisle.ErrAisleDecommissioned) {
			t.Fatalf("SetCentreline on a retired aisle: %v", err)
		}
	case seg.IsZero():
		// The zero segment is refused with a plain error (no sentinel is documented), never the retired one.
		if err == nil || errors.Is(err, aisle.ErrAisleDecommissioned) {
			t.Fatalf("SetCentreline(zero segment): %v", err)
		}
	default:
		if err != nil {
			t.Fatalf("SetCentreline: %v", err)
		}
		h.cov.action("SetCentreline/ok")
		h.centreline = seg
		return
	}
	h.cov.action("SetCentreline/refused")
	if after := viewOfAisle(h.a); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused SetCentreline changed the aisle\nbefore %+v\nafter  %+v", before, after)
	}
}

func (h *aisleHarness) decommission(t *rapid.T) {
	err := h.a.Decommission()
	if h.retired {
		if !errors.Is(err, aisle.ErrAlreadyDecommissioned) {
			t.Fatalf("second Decommission: %v", err)
		}
		h.cov.action("Decommission/refused")
		return
	}
	if err != nil {
		t.Fatalf("Decommission: %v", err)
	}
	h.cov.action("Decommission/ok")
	h.retired = true
}

func (h *aisleHarness) check(t *rapid.T) {
	want := h.fixed
	want.Status, want.Active, want.Centreline = shared.Active, !h.retired, h.centreline
	want.Profile = fmt.Sprintf("%v", h.profile)
	if h.retired {
		want.Status = shared.Decommissioned
	}
	got := viewOfAisle(h.a)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("aisle differs from the model\ngot  %+v\nwant %+v", got, want)
	}
	a := h.a
	restored := aisle.RehydrateAisle(a.ZoneID(), a.AisleCode(), a.SequenceHint(), a.Direction(), a.Status(), a.Centreline()).
		WithPersistedAccessProfile(a.AccessProfile())
	if back := viewOfAisle(restored); !reflect.DeepEqual(back, got) {
		t.Fatalf("RehydrateAisle(stored aisle) differs\naisle    %+v\nrestored %+v", got, back)
	}
	h.cov.state("aisle-" + string(got.Status))
	if !got.Centreline.IsZero() {
		h.cov.state("aisle-centreline")
	}
}

func runAisleModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		hint := rapid.SampledFrom([]int{0, 1, 7, 999}).Draw(t, "hint")
		dir := rapid.SampledFrom([]shared.Direction{shared.OneWay, shared.TwoWay}).Draw(t, "direction")
		a, err := aisle.NewAisle("WH1-STOR-AMB", "A07", hint, dir)
		if err != nil {
			t.Fatalf("NewAisle: %v", err)
		}
		h := &aisleHarness{a: a, cov: cov, fixed: aisleView{ID: "WH1-STOR-AMB-A07", Zone: "WH1-STOR-AMB", Code: "A07", Hint: hint, Direction: dir}}
		h.check(t)
		t.Repeat(map[string]func(*rapid.T){"SetCentreline": h.setCentreline, "Decommission": h.decommission, "DeclareAccessProfile": h.declareProfile, "": h.check})
	})
}

// TestAisleModelProp: over any sequence of SetCentreline, DeclareAccessProfile and Decommission (legal and illegal), an aisle
// matches the model: a real centreline is recorded and replaces the previous one, the zero segment is refused,
// a retired aisle refuses a centreline with ErrAisleDecommissioned and a second retirement with
// ErrAlreadyDecommissioned, a refusal changes nothing, and RehydrateAisle of the stored aisle equals it.
func TestAisleModelProp(t *testing.T) {
	runAisleModel(t, nil)
}

// TestAisleModelPropCoverage: every command runs accepted and refused, and a retired aisle and an aisle with
// a centreline are both reached at rapid's default check count.
func TestAisleModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runAisleModel(t, cov)
	cov.require(t, []string{"SetCentreline/ok", "SetCentreline/refused", "Decommission/ok", "Decommission/refused", "DeclareAccessProfile/ok", "DeclareAccessProfile/refused"},
		[]string{"aisle-Active", "aisle-Decommissioned", "aisle-centreline"})
}

// TestNewAisleValidationProp: NewAisle accepts exactly a non-empty zone id, a non-empty aisle code of
// [A-Z0-9] (both ends of each range included, their ASCII neighbours refused), a sequence hint >= 0 and a
// known direction, refusing in that order, and the aisle's id is ZONE-AISLE.
func TestNewAisleValidationProp(t *testing.T) {
	// Three runes in four come from [A-Z0-9] (both ends of each range always among them), the rest are
	// their ASCII neighbours and other refused characters, so accepted codes are common at 100 checks.
	validRune, invalidRune := rapid.SampledFrom([]rune("AZ09B5")), rapid.SampledFrom([]rune("@[/:a-"))
	alphabet := rapid.OneOf(validRune, validRune, validRune, invalidRune)
	rapid.Check(t, func(t *rapid.T) {
		zoneID := rapid.SampledFrom([]string{"", "WH1-STOR-AMB"}).Draw(t, "zone")
		code := string(rapid.SliceOfN(alphabet, 0, 3).Draw(t, "code"))
		hint := rapid.SampledFrom([]int{-2, -1, 0, 1, 50}).Draw(t, "hint")
		dir := rapid.SampledFrom([]shared.Direction{"OneWay", "TwoWay", "", "oneway", "Sideways"}).Draw(t, "direction")
		var want error
		switch {
		case zoneID == "":
			want = aisle.ErrEmptyZoneID
		case code == "":
			want = aisle.ErrEmptyAisleCode
		case strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "":
			want = aisle.ErrInvalidAisleCode
		case hint < 0:
			want = aisle.ErrNegativeSequenceHint
		case dir != "OneWay" && dir != "TwoWay":
			want = shared.ErrUnknownDirection
		}
		a, err := aisle.NewAisle(zoneID, code, hint, dir)
		if want != nil {
			if !errors.Is(err, want) || a != nil {
				t.Fatalf("NewAisle(%q, %q, %d, %q) = %v, %v; want %v", zoneID, code, hint, dir, a, err, want)
			}
			return
		}
		wantView := aisleView{ID: zoneID + "-" + code, Zone: zoneID, Code: code, Hint: hint, Direction: dir, Status: shared.Active, Active: true, Profile: fmt.Sprintf("%v", aisle.AccessProfile{})}
		if err != nil || !reflect.DeepEqual(viewOfAisle(a), wantView) {
			t.Fatalf("NewAisle(%q, %q, %d, %q): %v, %+v", zoneID, code, hint, dir, err, a)
		}
	})
}

// --- CrossAisle ----------------------------------------------------------------------------------------

type crossAisleView struct {
	Zone, From, To, Bay string
	Active              bool
}

func viewOfCrossAisle(c *aisle.CrossAisle) crossAisleView {
	return crossAisleView{Zone: c.ZoneID(), From: c.FromAisle(), To: c.ToAisle(), Bay: c.AtBay(), Active: c.IsActive()}
}

type crossAisleHarness struct {
	c       *aisle.CrossAisle
	fixed   crossAisleView
	retired bool
	cov     *modelCoverage
}

func (h *crossAisleHarness) decommission(t *rapid.T) {
	err := h.c.Decommission()
	if h.retired {
		if !errors.Is(err, aisle.ErrCrossAisleAlreadyDecommissioned) {
			t.Fatalf("second Decommission: %v", err)
		}
		h.cov.action("CrossDecommission/refused")
		return
	}
	if err != nil {
		t.Fatalf("Decommission: %v", err)
	}
	h.cov.action("CrossDecommission/ok")
	h.retired = true
}

// connects observes Connects for either end, an unknown aisle and the empty code; retirement does not change
// which aisles a walkway joins.
func (h *crossAisleHarness) connects(t *rapid.T) {
	asked := rapid.SampledFrom([]string{h.fixed.From, h.fixed.To, "A99", ""}).Draw(t, "asked")
	other, ok := h.c.Connects(asked)
	var want string
	switch asked {
	case h.fixed.From:
		want = h.fixed.To
	case h.fixed.To:
		want = h.fixed.From
	}
	if ok != (want != "") || other != want {
		t.Fatalf("Connects(%q) = %q, %v; want %q", asked, other, ok, want)
	}
	h.cov.action("Connects")
}

func (h *crossAisleHarness) check(t *rapid.T) {
	want := h.fixed
	want.Active = !h.retired
	got := viewOfCrossAisle(h.c)
	if got != want {
		t.Fatalf("cross-aisle %+v, model %+v", got, want)
	}
	if back := viewOfCrossAisle(aisle.RehydrateCrossAisle(got.Zone, got.From, got.To, got.Bay, !got.Active)); back != got {
		t.Fatalf("RehydrateCrossAisle(stored) = %+v, want %+v", back, got)
	}
	if got.Active {
		h.cov.state("cross-active")
	} else {
		h.cov.state("cross-retired")
	}
}

func runCrossAisleModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		from := rapid.SampledFrom([]string{"A01", "A07"}).Draw(t, "from")
		to := rapid.SampledFrom([]string{"A02", "A08"}).Draw(t, "to")
		bay := rapid.SampledFrom([]string{"01", "12"}).Draw(t, "bay")
		c, err := aisle.NewCrossAisle("WH1-STOR-AMB", from, to, bay)
		if err != nil {
			t.Fatalf("NewCrossAisle: %v", err)
		}
		h := &crossAisleHarness{c: c, cov: cov, fixed: crossAisleView{Zone: "WH1-STOR-AMB", From: from, To: to, Bay: bay}}
		h.check(t)
		t.Repeat(map[string]func(*rapid.T){"Decommission": h.decommission, "Connects": h.connects, "": h.check})
	})
}

// TestCrossAisleModelProp: over any sequence of Decommission and Connects, a cross-aisle is active until its
// first retirement, refuses a second one with ErrCrossAisleAlreadyDecommissioned, always connects exactly its
// two ends to each other (and nothing else), and RehydrateCrossAisle of the stored walkway equals it.
func TestCrossAisleModelProp(t *testing.T) {
	runCrossAisleModel(t, nil)
}

// TestCrossAisleModelPropCoverage: every command and both states are reached at the default check count.
func TestCrossAisleModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runCrossAisleModel(t, cov)
	cov.require(t, []string{"CrossDecommission/ok", "CrossDecommission/refused", "Connects"}, []string{"cross-active", "cross-retired"})
}

// TestNewCrossAisleValidationProp: NewCrossAisle refuses, in order, an empty zone, an empty from-aisle, an
// empty to-aisle, the same aisle at both ends and an empty bay, and otherwise builds an active walkway.
func TestNewCrossAisleValidationProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		zoneID := rapid.SampledFrom([]string{"", "WH1-STOR-AMB"}).Draw(t, "zone")
		from := rapid.SampledFrom([]string{"", "A01", "A02"}).Draw(t, "from")
		to := rapid.SampledFrom([]string{"", "A01", "A02"}).Draw(t, "to")
		bay := rapid.SampledFrom([]string{"", "05"}).Draw(t, "bay")
		var want error
		switch {
		case zoneID == "":
			want = aisle.ErrCrossAisleEmptyZoneID
		case from == "":
			want = aisle.ErrCrossAisleEmptyFromAisle
		case to == "":
			want = aisle.ErrCrossAisleEmptyToAisle
		case from == to:
			want = aisle.ErrCrossAisleSameAisle
		case bay == "":
			want = aisle.ErrCrossAisleEmptyBay
		}
		c, err := aisle.NewCrossAisle(zoneID, from, to, bay)
		if want != nil {
			if !errors.Is(err, want) || c != nil {
				t.Fatalf("NewCrossAisle(%q, %q, %q, %q) = %v, %v; want %v", zoneID, from, to, bay, c, err, want)
			}
			return
		}
		if err != nil || viewOfCrossAisle(c) != (crossAisleView{Zone: zoneID, From: from, To: to, Bay: bay, Active: true}) {
			t.Fatalf("NewCrossAisle(%q, %q, %q, %q): %v, %+v", zoneID, from, to, bay, err, c)
		}
	})
}
