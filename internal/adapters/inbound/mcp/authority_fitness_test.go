// Agentic Standard v2 (AS-1): every MCP tool declares exactly one authority
// level (ADR-0050). A tool that forgets, or that mutates state while claiming
// a read level, fails the build.
package mcp

import (
	"context"
	"fmt"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// authorityKey is the pinned tools/list _meta key (fleet contract). It is
// spelled out here instead of reusing authorityMetaKey so a rename of the
// production constant cannot silently move the sensor with it.
const authorityKey = "com.warehouse/authority"

// authorityOf returns the level a tool declares and whether it is a valid
// level string (L1..L4).
func authorityOf(tool *sdk.Tool) (string, bool) {
	level, ok := tool.Meta[authorityKey].(string)
	if !ok {
		return "", false
	}
	switch level {
	case "L1", "L2", "L3", "L4":
		return level, true
	}
	return level, false
}

// authorityViolation returns why tool breaks the authority rule, or "": a
// tool whose ReadOnlyHint is false must be L3 (no ADR grants L4 here); a
// read-only tool must be L1 or L2.
func authorityViolation(tool *sdk.Tool) string {
	level, ok := authorityOf(tool)
	if !ok {
		return fmt.Sprintf("must declare exactly one authority level L1..L4 in Meta[%q], got %v", authorityKey, tool.Meta[authorityKey])
	}
	readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	if !readOnly && level != "L3" {
		return fmt.Sprintf("has ReadOnlyHint=false so it must be L3 (L4 is forbidden here), got %s", level)
	}
	if readOnly && level != "L1" && level != "L2" {
		return fmt.Sprintf("is read-only so it must be L1 or L2, got %s", level)
	}
	return ""
}

// authorityTools lists EVERY tool the real server can register, including
// the conditional get_facility_catalog_growth_report (a reports client is
// configured), over an in-process session.
func authorityTools(t *testing.T) []*sdk.Tool {
	t.Helper()
	deps := newHarness(t).deps
	deps.Reports = &stubReports{}
	server := NewServer(deps)

	client := sdk.NewClient(&sdk.Implementation{Name: "authority", Version: "0"}, nil)
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	return res.Tools
}

// wantAuthority is the per-tool level table of ADR-0050. facility-layout is
// a read-only Open Host Service: every tool reads the map, none recommends.
var wantAuthority = map[string]string{
	"list_sites":                         "L1",
	"get_site_layout":                    "L1",
	"get_zone_grid":                      "L1",
	"list_functional_locations":          "L1",
	"get_zone_travel_graph":              "L1",
	"estimate_travel_distance":           "L1",
	"get_facility_catalog_growth_report": "L1",
}

// TestEveryAgentToolDeclaresAuthority (MCP half; the A2A half lives in the
// a2a package under the same name) asserts: exactly one valid level per
// tool; every tool whose ReadOnlyHint is false is L3; every read-only tool
// is L1 or L2; and each tool carries the level ADR-0050 assigns it.
func TestEveryAgentToolDeclaresAuthority(t *testing.T) {
	tools := authorityTools(t)
	if len(tools) == 0 {
		t.Fatal("no tools registered; the sensor is looking at nothing")
	}
	seen := map[string]bool{}
	for _, tool := range tools {
		if v := authorityViolation(tool); v != "" {
			t.Errorf("tool %q %s", tool.Name, v)
		}
		wantLevel, known := wantAuthority[tool.Name]
		if !known {
			t.Errorf("unexpected tool %q on the registry", tool.Name)
			continue
		}
		if level, _ := authorityOf(tool); level != wantLevel {
			t.Errorf("tool %q authority = %q, want %q", tool.Name, level, wantLevel)
		}
		seen[tool.Name] = true
	}
	for name := range wantAuthority {
		if !seen[name] {
			t.Errorf("tool %q missing from the registry", name)
		}
	}
}

// TestToolAuthoritySensorFailsOnBadTools proves the sensor can fail.
func TestToolAuthoritySensorFailsOnBadTools(t *testing.T) {
	cases := []struct {
		name     string
		level    any
		readOnly bool
		bad      bool
	}{
		{"read L1", "L1", true, false},
		{"read L2", "L2", true, false},
		{"write L3", "L3", false, false},
		{"missing", nil, true, true},
		{"not a string", 1, true, true},
		{"unknown level", "L5", true, true},
		{"read L3", "L3", true, true},
		{"write L1", "L1", false, true},
		{"write L4", "L4", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := &sdk.Tool{Annotations: &sdk.ToolAnnotations{ReadOnlyHint: tc.readOnly}}
			if tc.level != nil {
				tool.Meta = sdk.Meta{authorityKey: tc.level}
			}
			if got := authorityViolation(tool) != ""; got != tc.bad {
				t.Fatalf("violation=%v, want %v", got, tc.bad)
			}
		})
	}
}
