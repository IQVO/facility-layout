package architecture

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestOpenAPIAisleSurfacesCarryTheAccessProfile pins the ADR 0054 read
// contract: every schema that shows an aisle declares the optional
// accessClass and levelAccess (never required, so an aisle that declared no
// profile reads as before), and the classification read declares the
// optional resolved accessClass.
func TestOpenAPIAisleSurfacesCarryTheAccessProfile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "apis", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read OpenAPI contract: %v", err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string       `yaml:"required"`
				Properties map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse OpenAPI contract: %v", err)
	}
	for schema, props := range map[string][]string{
		"Aisle":                  {"accessClass", "levelAccess"},
		"AisleLayout":            {"accessClass", "levelAccess"},
		"GridColumn":             {"accessClass", "levelAccess"},
		"LocationClassification": {"accessClass"},
	} {
		got, ok := doc.Components.Schemas[schema]
		if !ok {
			t.Errorf("schema %s is missing", schema)
			continue
		}
		for _, p := range props {
			if _, declared := got.Properties[p]; !declared {
				t.Errorf("schema %s does not declare %s", schema, p)
			}
			for _, r := range got.Required {
				if r == p {
					t.Errorf("schema %s requires %s: it must stay optional, omitted when none", schema, p)
				}
			}
		}
	}
}
