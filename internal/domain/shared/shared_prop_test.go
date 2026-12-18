package shared_test

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

const propSegmentAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func propSegment(t *rapid.T, label string) string {
	return rapid.StringOfN(rapid.RuneFrom([]rune(propSegmentAlphabet)), 1, 6, -1).Draw(t, label)
}

// TestLocationCodeRoundTripProp: seven valid segments build a code whose accessors return them, whose
// string form is the hyphen-joined segments, and which parses back to an equal code.
func TestLocationCodeRoundTripProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		seg := make([]string, 7)
		for i, label := range []string{"site", "area", "zone", "aisle", "bay", "level", "position"} {
			seg[i] = propSegment(t, label)
		}
		code, err := shared.NewLocationCode(seg[0], seg[1], seg[2], seg[3], seg[4], seg[5], seg[6])
		if err != nil {
			t.Fatalf("NewLocationCode(%v): %v", seg, err)
		}
		if code.IsZero() {
			t.Fatalf("a built code reports IsZero")
		}
		got := []string{code.Site(), code.Area(), code.Zone(), code.Aisle(), code.Bay(), code.Level(), code.Position()}
		for i := range seg {
			if got[i] != seg[i] {
				t.Fatalf("segment %d = %q, want %q", i, got[i], seg[i])
			}
		}
		text := strings.Join(seg, "-")
		if code.String() != text {
			t.Fatalf("String() = %q, want %q", code.String(), text)
		}
		parsed, err := shared.ParseLocationCode(text)
		if err != nil || parsed != code {
			t.Fatalf("ParseLocationCode(%q) = %v, %v; want %v", text, parsed, err, code)
		}
		if code.ZoneID() != strings.Join(seg[:3], "-") || code.AisleID() != strings.Join(seg[:4], "-") {
			t.Fatalf("ZoneID %q / AisleID %q do not match the first segments of %q", code.ZoneID(), code.AisleID(), text)
		}
	})
}

// propValidLocationText is the independent definition of the grammar: seven hyphen-separated, non-empty
// segments of [A-Z0-9].
func propValidLocationText(s string) bool {
	parts := strings.Split(s, "-")
	if len(parts) != 7 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, propSegmentAlphabet) != "" {
			return false
		}
	}
	return true
}

// TestParseLocationCodeAcceptsExactlyTheGrammarProp: for any text (random, or a valid code with one
// character swapped for a hostile one) the parser accepts exactly the grammar, and an accepted text is
// returned unchanged by String().
func TestParseLocationCodeAcceptsExactlyTheGrammarProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		valid := "WH1-STOR-AMB-A07-03-02-B"
		runes := []rune(valid)
		idx := rapid.IntRange(0, len(runes)-1).Draw(t, "idx")
		runes[idx] = rapid.SampledFrom([]rune("-aZ0 _\x00é")).Draw(t, "swap")
		text := rapid.OneOf(rapid.String(), rapid.Just(string(runes)), rapid.Just(valid)).Draw(t, "text")
		code, err := shared.ParseLocationCode(text)
		if (err == nil) != propValidLocationText(text) {
			t.Fatalf("ParseLocationCode(%q): err %v, grammar says valid=%v", text, err, propValidLocationText(text))
		}
		if err != nil {
			if !errors.Is(err, shared.ErrMalformedLocationCode) && !errors.Is(err, shared.ErrEmptyLocationSegment) && !errors.Is(err, shared.ErrInvalidLocationSegment) {
				t.Fatalf("ParseLocationCode(%q) returned an unclassified error: %v", text, err)
			}
			return
		}
		if code.String() != text {
			t.Fatalf("ParseLocationCode(%q).String() = %q", text, code.String())
		}
	})
}

// FuzzParseLocationCode: never panics; an accepted text is exactly the grammar and rebuilds to itself.
func FuzzParseLocationCode(f *testing.F) {
	for _, s := range []string{"", "WH1-STOR-AMB-A07-03-02-B", "a-b-c-d-e-f-g", "A-B-C-D-E-F", "A-B-C-D-E-F-G-H", "A--C-D-E-F-G", "A-B-C-D-E-F-\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		code, err := shared.ParseLocationCode(s)
		if (err == nil) != propValidLocationText(s) {
			t.Fatalf("ParseLocationCode(%q): err %v, grammar says valid=%v", s, err, propValidLocationText(s))
		}
		if err == nil && code.String() != s {
			t.Fatalf("ParseLocationCode(%q).String() = %q", s, code.String())
		}
	})
}

func propDigits(t *rapid.T, label string, n int) string {
	return rapid.StringOfN(rapid.RuneFrom([]rune("0123456789")), n, n, -1).Draw(t, label)
}

// TestGLNCheckDigitProp: a 12-digit body plus its GS1 check digit is a valid GLN returned unchanged; every
// other final digit is refused; replacing any single digit of the body (keeping the check digit) is refused,
// because the mod-10 scheme detects every single-digit error; any other length is refused.
func TestGLNCheckDigitProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		body := propDigits(t, "body", 12)
		digit := shared.GLNCheckDigit(body)
		if digit < 0 || digit > 9 {
			t.Fatalf("GLNCheckDigit(%q) = %d", body, digit)
		}
		good := body + strconv.Itoa(digit)
		gln, err := shared.ParseGLN(good)
		if err != nil || gln.String() != good || gln.IsZero() {
			t.Fatalf("ParseGLN(%q) = %q, %v", good, gln, err)
		}
		wrong := (digit + rapid.IntRange(1, 9).Draw(t, "shift")) % 10
		if _, err := shared.ParseGLN(body + strconv.Itoa(wrong)); !errors.Is(err, shared.ErrInvalidGLN) {
			t.Fatalf("ParseGLN(%s%d) accepted, err %v", body, wrong, err)
		}
		pos := rapid.IntRange(0, 11).Draw(t, "pos")
		repl := (int(body[pos]-'0') + rapid.IntRange(1, 9).Draw(t, "replace")) % 10
		mutated := body[:pos] + strconv.Itoa(repl) + body[pos+1:] + strconv.Itoa(digit)
		if _, err := shared.ParseGLN(mutated); !errors.Is(err, shared.ErrInvalidGLN) {
			t.Fatalf("ParseGLN(%q) accepted a single-digit error of %q", mutated, good)
		}
		short := good[:rapid.IntRange(0, 12).Draw(t, "cut")]
		if _, err := shared.ParseGLN(short); !errors.Is(err, shared.ErrInvalidGLN) {
			t.Fatalf("ParseGLN(%q) accepted a short text", short)
		}
		if _, err := shared.ParseGLN(good + propDigits(t, "extra", 1)); !errors.Is(err, shared.ErrInvalidGLN) {
			t.Fatalf("ParseGLN accepted a 14-digit text")
		}
	})
}

// FuzzParseGLN: never panics; an accepted text is 13 ASCII digits whose last digit is the check digit of
// the first twelve, and it is returned unchanged.
func FuzzParseGLN(f *testing.F) {
	for _, s := range []string{"", "0000000000000", "4006381333931", "4006381333932", "400638133393", "40063813339311", "40063813339３1", "abcdefghijklm"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		gln, err := shared.ParseGLN(s)
		if err != nil {
			if !errors.Is(err, shared.ErrInvalidGLN) {
				t.Fatalf("ParseGLN(%q): unclassified error %v", s, err)
			}
			return
		}
		if len(s) != 13 || gln.String() != s {
			t.Fatalf("ParseGLN(%q) = %q", s, gln)
		}
		for i := 0; i < 13; i++ {
			if s[i] < '0' || s[i] > '9' {
				t.Fatalf("ParseGLN(%q) accepted a non-digit", s)
			}
		}
		if shared.GLNCheckDigit(s[:12]) != int(s[12]-'0') {
			t.Fatalf("ParseGLN(%q) accepted a wrong check digit", s)
		}
	})
}

// propParser adapts one closed-vocabulary parser: the values it must accept, and what it answers.
type propParser struct {
	name  string
	valid []string
	parse func(string) (string, error)
}

func propParsers() []propParser {
	return []propParser{
		{"TemperatureClass", []string{"Ambient", "Chilled", "Frozen"}, func(s string) (string, error) { v, err := shared.ParseTemperatureClass(s); return string(v), err }},
		{"Direction", []string{"OneWay", "TwoWay"}, func(s string) (string, error) { v, err := shared.ParseDirection(s); return string(v), err }},
		{"Status", []string{"Active", "UnderMaintenance", "Decommissioned"}, func(s string) (string, error) { v, err := shared.ParseStatus(s); return string(v), err }},
		{"HandlingUnit", []string{"EACH", "CASE", "PALLET"}, func(s string) (string, error) { v, err := shared.ParseHandlingUnit(s); return string(v), err }},
		{"TrafficMode", []string{"PEDESTRIAN", "ROBOT_ONLY", "SHARED"}, func(s string) (string, error) { v, err := shared.ParseTrafficMode(s); return string(v), err }},
		{"SpotKind", []string{"PARKING", "HOLDING", "REEFER_PLUG", "HAZMAT", "STAGING_LANE"}, func(s string) (string, error) { v, err := shared.ParseSpotKind(s); return string(v), err }},
		{"OutOfServiceReason", []string{"REPAIR", "CLEANING", "DAMAGE", "INSPECTION", "OTHER"}, func(s string) (string, error) { v, err := shared.ParseOutOfServiceReason(s); return string(v), err }},
	}
}

// TestClosedVocabularyParsersProp: for any text each parser accepts exactly its documented values, returns
// them unchanged (Parse(String(x)) == x, no case folding or trimming), and refuses everything else with a
// non-nil error and the empty value.
func TestClosedVocabularyParsersProp(t *testing.T) {
	parsers := propParsers()
	rapid.Check(t, func(t *rapid.T) {
		p := rapid.SampledFrom(parsers).Draw(t, "parser")
		base := rapid.SampledFrom(p.valid).Draw(t, "base")
		text := rapid.OneOf(
			rapid.String(),
			rapid.Just(base),
			rapid.Just(strings.ToLower(base)),
			rapid.Just(" "+base),
			rapid.Just(base+" "),
			rapid.Just(base+"\x00"),
		).Draw(t, "text")
		want := false
		for _, v := range p.valid {
			if v == text {
				want = true
			}
		}
		got, err := p.parse(text)
		if (err == nil) != want {
			t.Fatalf("%s parse(%q): err %v, want accepted=%v", p.name, text, err, want)
		}
		if want && got != text {
			t.Fatalf("%s parse(%q) = %q, want it unchanged", p.name, text, got)
		}
		if !want && got != "" {
			t.Fatalf("%s parse(%q) refused but returned %q", p.name, text, got)
		}
	})
}

// TestOutOfServiceReasonsListIsTheVocabulary: OutOfServiceReasons lists exactly the values the parser accepts.
func TestOutOfServiceReasonsListIsTheVocabulary(t *testing.T) {
	for _, r := range shared.OutOfServiceReasons() {
		got, err := shared.ParseOutOfServiceReason(string(r))
		if err != nil || got != r {
			t.Fatalf("listed reason %q: parse = %q, %v", r, got, err)
		}
	}
}

// TestCapacityDimensionsPointValidityProp: constructors accept exactly the documented ranges (capacity and
// dimensions strictly positive, z not negative), return what they were given, and an accepted value is never
// the zero value (the origin point (0,0,0) included).
func TestCapacityDimensionsPointValidityProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a := rapid.Float64Range(-10, 10).Draw(t, "a")
		b := rapid.Float64Range(-10, 10).Draw(t, "b")
		c := rapid.Float64Range(-10, 10).Draw(t, "c")
		propCheckCapacity(t, a, b)
		propCheckDimensions(t, a, b, c)
		propCheckPoint(t, a, b, c)
	})
}

func propCheckCapacity(t *rapid.T, weight, volume float64) {
	capacity, err := shared.NewCapacity(weight, volume)
	switch {
	case weight <= 0:
		if !errors.Is(err, shared.ErrInvalidMaxWeight) {
			t.Fatalf("NewCapacity(%v,%v): %v, want ErrInvalidMaxWeight", weight, volume, err)
		}
	case volume <= 0:
		if !errors.Is(err, shared.ErrInvalidMaxVolume) {
			t.Fatalf("NewCapacity(%v,%v): %v, want ErrInvalidMaxVolume", weight, volume, err)
		}
	default:
		if err != nil || capacity.IsZero() || capacity.MaxWeightKg() != weight || capacity.MaxVolumeM3() != volume {
			t.Fatalf("NewCapacity(%v,%v) = %+v, %v", weight, volume, capacity, err)
		}
	}
}

func propCheckDimensions(t *rapid.T, w, d, h float64) {
	dims, err := shared.NewDimensions(w, d, h)
	valid := w > 0 && d > 0 && h > 0
	if (err == nil) != valid {
		t.Fatalf("NewDimensions(%v,%v,%v): err %v, want accepted=%v", w, d, h, err, valid)
	}
	if valid && (dims.IsZero() || dims.WidthM() != w || dims.DepthM() != d || dims.HeightM() != h) {
		t.Fatalf("NewDimensions(%v,%v,%v) = %+v", w, d, h, dims)
	}
}

func propCheckPoint(t *rapid.T, x, y, z float64) {
	point, err := shared.NewPoint3D(x, y, z)
	valid := z >= 0
	if (err == nil) != valid {
		t.Fatalf("NewPoint3D(%v,%v,%v): err %v, want accepted=%v", x, y, z, err, valid)
	}
	if valid && (point.IsZero() || point.XM() != x || point.YM() != y || point.ZM() != z) {
		t.Fatalf("NewPoint3D(%v,%v,%v) = %+v", x, y, z, point)
	}
}

func propPoint(t *rapid.T, label string) shared.Point3D {
	p, err := shared.NewPoint3D(
		rapid.Float64Range(-100, 100).Draw(t, label+"X"),
		rapid.Float64Range(-100, 100).Draw(t, label+"Y"),
		rapid.Float64Range(0, 100).Draw(t, label+"Z"),
	)
	if err != nil {
		t.Fatalf("NewPoint3D: %v", err)
	}
	return p
}

func propDist(a, b shared.Point3D) float64 {
	return math.Sqrt(math.Pow(a.XM()-b.XM(), 2) + math.Pow(a.YM()-b.YM(), 2) + math.Pow(a.ZM()-b.ZM(), 2))
}

// TestSegmentDistanceProp: for a real segment, LengthM is the distance between the endpoints and is the
// same in both directions; DistanceToPoint is never negative, is no larger than the distance to either
// endpoint or to any point of the segment, and is zero for the points on it.
func TestSegmentDistanceProp(t *testing.T) {
	const eps = 1e-6
	rapid.Check(t, func(t *rapid.T) {
		start, end, p := propPoint(t, "start"), propPoint(t, "end"), propPoint(t, "p")
		seg, err := shared.NewSegment(start, end)
		if err != nil {
			if !errors.Is(err, shared.ErrSegmentStartEndEqual) {
				t.Fatalf("NewSegment: %v", err)
			}
			return
		}
		rev, _ := shared.NewSegment(end, start)
		if math.Abs(seg.LengthM()-propDist(start, end)) > eps || math.Abs(seg.LengthM()-rev.LengthM()) > eps {
			t.Fatalf("LengthM = %v, endpoints are %v apart, reversed %v", seg.LengthM(), propDist(start, end), rev.LengthM())
		}
		d := seg.DistanceToPoint(p)
		if d < 0 || math.IsNaN(d) {
			t.Fatalf("DistanceToPoint = %v", d)
		}
		if d > propDist(p, start)+eps || d > propDist(p, end)+eps {
			t.Fatalf("DistanceToPoint %v exceeds the distance to an endpoint (%v, %v)", d, propDist(p, start), propDist(p, end))
		}
		tt := rapid.Float64Range(0, 1).Draw(t, "t")
		q, err := shared.NewPoint3D(start.XM()+tt*(end.XM()-start.XM()), start.YM()+tt*(end.YM()-start.YM()), start.ZM()+tt*(end.ZM()-start.ZM()))
		if err != nil {
			t.Skip()
		}
		if d > propDist(p, q)+eps {
			t.Fatalf("DistanceToPoint %v exceeds the distance %v to the point at t=%v of the segment", d, propDist(p, q), tt)
		}
		if on := seg.DistanceToPoint(q); on > eps*(1+seg.LengthM()) {
			t.Fatalf("a point on the segment (t=%v) is %v away from it", tt, on)
		}
	})
}
