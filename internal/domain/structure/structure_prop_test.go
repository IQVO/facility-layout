package structure_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/structure"
)

var propKinds = map[structure.Kind]bool{"Wall": true, "Column": true, "Office": true, "Conveyor": true, "Other": true}

// predictFixedStructure is the documented refusal order of NewFixedStructure (nil = accepted).
func predictFixedStructure(id, siteCode string, kind structure.Kind, footprint shared.Rect, label string) error {
	switch {
	case id == "":
		return structure.ErrEmptyID
	case siteCode == "":
		return structure.ErrEmptySiteCode
	case kind == "":
		return structure.ErrEmptyKind
	case !propKinds[kind]:
		return structure.ErrUnknownKind
	case footprint.IsZero():
		return structure.ErrEmptyFootprint
	case label == "":
		return structure.ErrEmptyLabel
	}
	return nil
}

func propCheckParseKind(t *rapid.T, kind structure.Kind) {
	parsed, err := structure.ParseKind(string(kind))
	var want error
	switch {
	case kind == "":
		want = structure.ErrEmptyKind
	case !propKinds[kind]:
		want = structure.ErrUnknownKind
	}
	if want == nil && (err != nil || parsed != kind) {
		t.Fatalf("ParseKind(%q) = %q, %v", kind, parsed, err)
	}
	if want != nil && (!errors.Is(err, want) || parsed != "") {
		t.Fatalf("ParseKind(%q) = %q, %v; want %v", kind, parsed, err, want)
	}
}

// TestFixedStructureValidationProp (class B, constructor postconditions + a round trip): NewFixedStructure
// refuses, in the documented order, an empty id, an empty site code, an empty kind (ErrEmptyKind) or one that
// is not Wall/Column/Office/Conveyor/Other (ErrUnknownKind, exact spelling), a zero footprint and an empty
// label; otherwise it returns exactly what it was given, and RehydrateFixedStructure of those fields is equal.
// ParseKind accepts exactly the five kinds, unchanged.
func TestFixedStructureValidationProp(t *testing.T) {
	origin, _ := shared.NewPoint3D(1, 2, 0)
	size, _ := shared.NewDimensions(3, 0.5, 4)
	rect, err := shared.NewRect(origin, size)
	if err != nil {
		t.Fatalf("rect: %v", err)
	}
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.SampledFrom([]string{"", "fs-1"}).Draw(t, "id")
		siteCode := rapid.SampledFrom([]string{"", "WH1"}).Draw(t, "site")
		kind := rapid.SampledFrom([]structure.Kind{"Wall", "Column", "Office", "Conveyor", "Other", "", "wall", "Door", "Wall "}).Draw(t, "kind")
		footprint := rapid.SampledFrom([]shared.Rect{{}, rect}).Draw(t, "footprint")
		label := rapid.SampledFrom([]string{"", "North wall"}).Draw(t, "label")
		propCheckParseKind(t, kind)

		want := predictFixedStructure(id, siteCode, kind, footprint, label)
		f, err := structure.NewFixedStructure(id, siteCode, kind, footprint, label)
		if want != nil {
			if !errors.Is(err, want) || f != nil {
				t.Fatalf("NewFixedStructure(%q, %q, %q, %v, %q) = %v, %v; want %v", id, siteCode, kind, footprint, label, f, err, want)
			}
			return
		}
		if err != nil || f.ID() != id || f.SiteCode() != siteCode || f.Kind() != kind || f.Footprint() != footprint || f.Label() != label {
			t.Fatalf("NewFixedStructure(%q, %q, %q, %v, %q) = %+v, %v", id, siteCode, kind, footprint, label, f, err)
		}
		if r := structure.RehydrateFixedStructure(f.ID(), f.SiteCode(), f.Kind(), f.Footprint(), f.Label()); *r != *f {
			t.Fatalf("RehydrateFixedStructure = %+v, want %+v", r, f)
		}
	})
}
