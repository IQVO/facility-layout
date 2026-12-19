package zone_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// zoneModel is what a Zone must look like after any sequence of commands (ADR-0017 pitches, ADR-0045 GLN,
// ADR-0049 traffic mode), written from the documented rules, not from zone.go. The model stores the
// EFFECTIVE pitch: 1.2 m / 1.5 m until a positive override is set.
type zoneModel struct {
	mode    shared.TrafficMode
	bay     float64
	level   float64
	gln     shared.GLN
	retired bool
}

type zoneView struct {
	ID, Site, Area, Code string
	Temperature          shared.TemperatureClass
	Hazmat               bool
	Status               shared.Status
	Active               bool
	Mode                 shared.TrafficMode
	Bay, Level           float64
	GLN                  shared.GLN
}

func viewOfZone(z *zone.Zone) zoneView {
	return zoneView{
		ID: z.ID(), Site: z.SiteCode(), Area: z.AreaCode(), Code: z.ZoneCode(), Temperature: z.TemperatureClass(),
		Hazmat: z.Hazmat(), Status: z.Status(), Active: z.IsActive(), Mode: z.TrafficMode(), Bay: z.BayPitchM(),
		Level: z.LevelPitchM(), GLN: z.GLN(),
	}
}

var modelTrafficModes = map[shared.TrafficMode]bool{"PEDESTRIAN": true, "ROBOT_ONLY": true, "SHARED": true}

type zoneHarness struct {
	z     *zone.Zone
	m     zoneModel
	fixed zoneView
	cov   *modelCoverage
}

// newZoneHarness builds a zone with NewZone, or (a third of the time) rebuilds one stored before ADR-0049
// with RehydrateZone alone: no traffic mode recorded and raw pitches that may be zero or negative.
func newZoneHarness(t *rapid.T, cov *modelCoverage) *zoneHarness {
	hazmat := rapid.Bool().Draw(t, "hazmat")
	temp := rapid.SampledFrom([]shared.TemperatureClass{shared.Ambient, shared.Chilled, shared.Frozen}).Draw(t, "temperature")
	h := &zoneHarness{m: zoneModel{mode: "PEDESTRIAN", bay: 1.2, level: 1.5}, cov: cov}
	if rapid.IntRange(0, 2).Draw(t, "rehydrated") == 0 {
		bay := rapid.SampledFrom([]float64{0, -1, 2.5}).Draw(t, "storedBay")
		level := rapid.SampledFrom([]float64{0, -0.5, 3}).Draw(t, "storedLevel")
		h.z = zone.RehydrateZone("WH1", "STOR", "AMB", temp, hazmat, shared.Active, bay, level)
		if bay > 0 {
			h.m.bay = bay
		}
		if level > 0 {
			h.m.level = level
		}
		cov.state("rehydrated")
	} else {
		z, err := zone.NewZone("WH1", "STOR", "AMB", temp, hazmat)
		if err != nil {
			t.Fatalf("NewZone: %v", err)
		}
		h.z = z
	}
	h.fixed = zoneView{ID: "WH1-STOR-AMB", Site: "WH1", Area: "STOR", Code: "AMB", Temperature: temp, Hazmat: hazmat}
	return h
}

func (h *zoneHarness) expect(t *rapid.T, op string, got, want error, before zoneView) bool {
	switch {
	case want != nil && !errors.Is(got, want):
		t.Fatalf("%s: got %v, want %v", op, got, want)
	case want == nil && got != nil:
		t.Fatalf("%s: refused with %v, the model accepts it", op, got)
	case want != nil:
		h.cov.action(op + "/refused")
		if after := viewOfZone(h.z); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: refused, but the zone changed\nbefore %+v\nafter  %+v", op, before, after)
		}
		return false
	}
	return true
}

func (h *zoneHarness) declareTrafficMode(t *rapid.T) {
	m := rapid.SampledFrom([]shared.TrafficMode{"PEDESTRIAN", "ROBOT_ONLY", "SHARED", "", "pedestrian", "FORKLIFT"}).Draw(t, "mode")
	var want error
	switch {
	case h.m.retired:
		want = zone.ErrZoneDecommissioned
	case !modelTrafficModes[m]:
		want = shared.ErrUnknownTrafficMode
	}
	before := viewOfZone(h.z)
	previous, err := h.z.DeclareTrafficMode(m)
	if !h.expect(t, "DeclareTrafficMode", err, want, before) {
		if previous != "" {
			t.Fatalf("a refused declaration answered previous %q", previous)
		}
		return
	}
	if previous != h.m.mode {
		t.Fatalf("DeclareTrafficMode(%q) answered previous %q, the zone held %q", m, previous, h.m.mode)
	}
	if m == h.m.mode {
		h.cov.action("DeclareTrafficMode/noop")
	} else {
		h.cov.action("DeclareTrafficMode/ok")
	}
	h.m.mode = m
}

// setPitch is accepted on any zone, retired or not: ADR-0017 does not freeze the pitch overrides (unlike the
// traffic mode; see PBT.md Observations).
func (h *zoneHarness) setPitch(t *rapid.T) {
	b := rapid.SampledFrom([]float64{-1, 0, 0.5, 1.2, 2.75}).Draw(t, "bay")
	l := rapid.SampledFrom([]float64{-2, 0, 0.8, 1.5, 3.1}).Draw(t, "level")
	var want error
	if b <= 0 || l <= 0 {
		want = zone.ErrInvalidPitch
	}
	before := viewOfZone(h.z)
	if h.expect(t, "SetPitch", h.z.SetPitch(b, l), want, before) {
		h.cov.action("SetPitch/ok")
		h.m.bay, h.m.level = b, l
	}
}

// assignGLN is accepted on any zone, retired or not (ADR-0045 freezes only a retired site's or slot's GLN).
func (h *zoneHarness) assignGLN(t *rapid.T) {
	gln := rapid.SampledFrom([]shared.GLN{"4006381333931", "0614141000012", "4006381333932", "123", ""}).Draw(t, "gln")
	var want error
	if gln != "4006381333931" && gln != "0614141000012" {
		want = shared.ErrInvalidGLN
	}
	before := viewOfZone(h.z)
	if h.expect(t, "AssignGLN", h.z.AssignGLN(gln), want, before) {
		h.cov.action("AssignGLN/ok")
		h.m.gln = gln
	}
}

func (h *zoneHarness) decommission(t *rapid.T) {
	var want error
	if h.m.retired {
		want = zone.ErrAlreadyDecommissioned
	}
	before := viewOfZone(h.z)
	if h.expect(t, "Decommission", h.z.Decommission(), want, before) {
		h.cov.action("Decommission/ok")
		h.m.retired = true
	}
}

func (h *zoneHarness) wantView() zoneView {
	v := h.fixed
	v.Status, v.Active = shared.Active, !h.m.retired
	if h.m.retired {
		v.Status = shared.Decommissioned
	}
	v.Mode, v.Bay, v.Level, v.GLN = h.m.mode, h.m.bay, h.m.level, h.m.gln
	return v
}

// check is the invariant: the zone matches the model, its id is the site/area/zone join, the traffic mode is
// one of the three (never ""), and rebuilding it from what a repository stores gives the same zone.
func (h *zoneHarness) check(t *rapid.T) {
	got := viewOfZone(h.z)
	if want := h.wantView(); !reflect.DeepEqual(got, want) {
		t.Fatalf("zone differs from the model\ngot  %+v\nwant %+v", got, want)
	}
	if !modelTrafficModes[got.Mode] {
		t.Fatalf("traffic mode %q is not one of the three", got.Mode)
	}
	z := h.z
	restored := zone.RehydrateZone(z.SiteCode(), z.AreaCode(), z.ZoneCode(), z.TemperatureClass(), z.Hazmat(), z.Status(), z.BayPitchM(), z.LevelPitchM()).
		WithPersistedGLN(z.GLN()).WithPersistedTrafficMode(z.TrafficMode())
	if back := viewOfZone(restored); !reflect.DeepEqual(back, got) {
		t.Fatalf("RehydrateZone(stored zone) differs\nzone     %+v\nrestored %+v", got, back)
	}
	h.cov.state(string(got.Status))
	if got.Mode != "PEDESTRIAN" {
		h.cov.state("mode-" + string(got.Mode))
	}
}

func runZoneModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newZoneHarness(t, cov)
		h.check(t)
		t.Repeat(map[string]func(*rapid.T){
			"DeclareTrafficMode": h.declareTrafficMode,
			"SetPitch":           h.setPitch,
			"AssignGLN":          h.assignGLN,
			"Decommission":       h.decommission,
			"":                   h.check,
		})
	})
}

// TestZoneModelProp: over any sequence of Zone commands, legal and illegal, a zone matches an independent
// model: it starts PEDESTRIAN (also when stored before ADR-0049), a declaration answers the mode it replaced
// and a repeat is a no-op, an unknown mode or a retired zone is refused and changes nothing; a pitch override
// is accepted only when both values are strictly positive, and until then the effective pitch is 1.2 m / 1.5 m
// (also for a stored zero or negative pitch); a GLN must pass the GS1 check; Decommission is one-way; and
// Rehydrate of the stored zone equals the zone.
func TestZoneModelProp(t *testing.T) {
	runZoneModel(t, nil)
}

// TestZoneModelPropCoverage: at rapid's default check count every command runs accepted and refused, a
// declaration also runs as a no-op, and the generators reach a retired zone, both non-default traffic modes
// and a zone rehydrated from storage.
func TestZoneModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runZoneModel(t, cov)
	cov.require(t,
		[]string{
			"DeclareTrafficMode/ok", "DeclareTrafficMode/noop", "DeclareTrafficMode/refused", "SetPitch/ok", "SetPitch/refused",
			"AssignGLN/ok", "AssignGLN/refused", "Decommission/ok", "Decommission/refused",
		},
		[]string{"Active", "Decommissioned", "mode-ROBOT_ONLY", "mode-SHARED", "rehydrated"})
}

// TestNewZoneValidationProp: NewZone accepts exactly non-empty site, area and zone codes of [A-Z0-9] (the
// ends of both ranges included, their ASCII neighbours refused) and a known temperature class, refusing in
// the documented order (empty site, empty area, empty zone, a bad character in site then area then zone, the
// temperature class), and builds an Active PEDESTRIAN zone whose id is SITE-AREA-ZONE with the default pitches.
func TestNewZoneValidationProp(t *testing.T) {
	// Three runes in four come from [A-Z0-9] (both ends of each range always among them), the rest are
	// their ASCII neighbours and other refused characters, so accepted codes are common at 100 checks.
	validRune, invalidRune := rapid.SampledFrom([]rune("AZ09K7")), rapid.SampledFrom([]rune("@[/:a-"))
	alphabet := rapid.OneOf(validRune, validRune, validRune, invalidRune)
	codeGen := rapid.Custom(func(t *rapid.T) string {
		return string(rapid.SliceOfN(alphabet, 0, 3).Draw(t, "runes"))
	})
	rapid.Check(t, func(t *rapid.T) {
		siteCode, area, code := codeGen.Draw(t, "site"), codeGen.Draw(t, "area"), codeGen.Draw(t, "zone")
		temp := rapid.SampledFrom([]shared.TemperatureClass{"Ambient", "Chilled", "Frozen", "", "ambient", "Hot"}).Draw(t, "temperature")
		hazmat := rapid.Bool().Draw(t, "hazmat")
		want := predictNewZone(siteCode, area, code, temp)
		z, err := zone.NewZone(siteCode, area, code, temp, hazmat)
		if want != nil {
			if !errors.Is(err, want) || z != nil {
				t.Fatalf("NewZone(%q, %q, %q, %q) = %v, %v; want %v", siteCode, area, code, temp, z, err, want)
			}
			return
		}
		wantView := zoneView{
			ID: siteCode + "-" + area + "-" + code, Site: siteCode, Area: area, Code: code, Temperature: temp, Hazmat: hazmat,
			Status: shared.Active, Active: true, Mode: "PEDESTRIAN", Bay: 1.2, Level: 1.5,
		}
		if err != nil || !reflect.DeepEqual(viewOfZone(z), wantView) {
			t.Fatalf("NewZone(%q, %q, %q, %q): %v, %+v", siteCode, area, code, temp, err, z)
		}
	})
}

func predictNewZone(siteCode, area, code string, temp shared.TemperatureClass) error {
	switch {
	case siteCode == "":
		return zone.ErrEmptySiteCode
	case area == "":
		return zone.ErrEmptyAreaCode
	case code == "":
		return zone.ErrEmptyZoneCode
	}
	for _, c := range []string{siteCode, area, code} {
		if strings.Trim(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
			return zone.ErrInvalidCode
		}
	}
	if temp != "Ambient" && temp != "Chilled" && temp != "Frozen" {
		return shared.ErrUnknownTemperatureClass
	}
	return nil
}
