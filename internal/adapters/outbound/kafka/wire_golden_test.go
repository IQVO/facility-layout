package kafka_test

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	outboundkafka "github.com/claudioed/facility-layout/internal/adapters/outbound/kafka"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// update rewrites the byte-exact wire golden files. It exists only to
// capture a baseline deliberately; CI never passes it.
var update = flag.Bool("update", false, "rewrite testdata/wire golden files")

// wireCase is one domain event whose complete CloudEvent bytes are pinned.
type wireCase struct {
	label string
	event shared.DomainEvent
}

// wireCases covers every published event type plus the shapes that exercise
// optional (`omitempty`) and non-UTC time handling, so a DTO that drifts from
// the original struct-tag wire shape fails here byte-for-byte.
func wireCases(t *testing.T) []wireCase {
	t.Helper()
	var out []wireCase
	for _, tc := range goldenCases(t) {
		out = append(out, wireCase{label: tc.name, event: tc.event})
	}
	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	code := mustLocationCode(t)
	zone := time.FixedZone("UTC+3", 3*60*60)
	out = append(out,
		wireCase{"SiteRegistered_nonUTC_nanos", shared.NewSiteRegistered(time.Date(2026, 2, 3, 4, 5, 6, 123456789, zone), "WH1", "Main", "UNSPECIFIED")},
		wireCase{"LocationTypeRegistered_noCapacity", shared.NewLocationTypeRegistered(at, "Dock", "Dock", shared.Capacity{})},
		wireCase{"LocationSlotRegistered_dock", shared.NewLocationSlotRegistered(at, code, "Dock", "Dock", "Inbound", []string{"Receiving", "Putaway"}, shared.Capacity{})},
		wireCase{"LocationSlotRegistered_handlingUnit", shared.NewLocationSlotRegistered(at, code, "PalletRack", "Storage", "", nil, shared.Capacity{}).WithHandlingUnit(shared.HandlingUnitCase)},
		wireCase{"SiteRegistered_gln", shared.NewSiteRegistered(at, "WH1", "Main", "NON_SORTABLE_FC").WithGLN(mustGLN(t, "4006381333931"))},
		wireCase{"ZoneRegistered_gln", shared.NewZoneRegistered(at, "WH1-YARD-NORTH", "WH1", "YARD", "NORTH", shared.Ambient, false).WithGLN(mustGLN(t, "5412345000013"))},
		wireCase{"LocationSlotRegistered_yardSpot", shared.NewLocationSlotRegistered(at, mustYardCode(t), "YardSpot", "Yard", "", nil, shared.Capacity{}).WithGLN(mustGLN(t, "4012345000009")).WithSpotKind(shared.SpotKindReeferPlug)},
		wireCase{"LocationSlotRegistered_dockGln", shared.NewLocationSlotRegistered(at, code, "Dock", "Dock", "Inbound", nil, shared.Capacity{}).WithGLN(mustGLN(t, "9780201379624"))},
		wireCase{"LocationGeometryUpdated_noPickSequence", shared.NewLocationGeometryUpdated(at, code, mustPoint(t, 1, 2, 3), mustDims(t, 1.2, 1, 1.5), nil)},
		wireCase{"SiteCapabilityChanged_allOff", shared.NewSiteCapabilityChanged(at, "WH1", false, false, 0)},
		wireCase{"FacilityLayoutImported_zero", shared.NewFacilityLayoutImported(at, 0, 0, 0)},
	)
	for _, v := range accessProfileVariants() {
		if v.suffix != "" {
			out = append(out, wireCase{"AisleAccessProfileDeclared" + v.suffix, v.event})
		}
	}
	return out
}

// TestWireFormat_ByteIdenticalToGolden pins the complete structured-mode
// CloudEvent bytes (envelope + `data`) of every event type on both streams.
// The golden files were captured from the domain events' own struct-tag
// serialisation BEFORE the JSON shape moved into the adapter DTOs
// (cloudevents/wire.go); this test proves the move changed no byte.
func TestWireFormat_ByteIdenticalToGolden(t *testing.T) {
	streams := []struct {
		dir string
		enc outboundkafka.Encoder
	}{
		{"events", &outboundkafka.Publisher{}},
		{"analytics", &outboundkafka.AnalyticsPublisher{}},
	}
	for _, s := range streams {
		for _, tc := range wireCases(t) {
			t.Run(s.dir+"/"+tc.label, func(t *testing.T) {
				enc, err := s.enc.Encode(context.Background(), tc.event, goldenID)
				if err != nil {
					t.Fatalf("Encode: %v", err)
				}
				assertWireGolden(t, filepath.Join("testdata", "wire", s.dir, tc.label+".json"), enc.Value)
			})
		}
	}
}

// assertWireGolden compares got with the golden file at path byte-for-byte,
// or rewrites the file when -update is set.
func assertWireGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to capture a baseline): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("wire bytes changed\n got: %s\nwant: %s", got, want)
	}
}
