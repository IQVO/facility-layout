package placement_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

var (
	propZoneCodes = []string{"AMB", "CHL", "FRZ", "HAZ"}
	propTemps     = []shared.TemperatureClass{shared.Ambient, shared.Chilled, shared.Frozen}
	propTypes     = []string{"PalletRack", "Shelf", "ToteWall", "BulkFloor"}
)

func propAttrs(t *rapid.T) placement.ZoneAttributes {
	code := rapid.SampledFrom(propZoneCodes).Draw(t, "zoneCode")
	return placement.ZoneAttributes{
		ZoneID:           "WH1-STOR-" + code,
		ZoneCode:         code,
		TemperatureClass: rapid.SampledFrom(propTemps).Draw(t, "temp"),
		Hazmat:           rapid.Bool().Draw(t, "hazmat"),
	}
}

// propPredicate draws a predicate with at least one constrained dimension.
func propPredicate(t *rapid.T) placement.ZonePredicate {
	for {
		zoneCode := rapid.SampledFrom(append([]string{""}, propZoneCodes...)).Draw(t, "pZone")
		temp := rapid.SampledFrom(append([]shared.TemperatureClass{""}, propTemps...)).Draw(t, "pTemp")
		var hazmat *bool
		if rapid.Bool().Draw(t, "pHasHazmat") {
			v := rapid.Bool().Draw(t, "pHazmat")
			hazmat = &v
		}
		if zoneCode == "" && temp == "" && hazmat == nil {
			continue
		}
		p, err := placement.NewZonePredicate(zoneCode, temp, hazmat)
		if err != nil {
			t.Fatalf("NewZonePredicate: %v", err)
		}
		return p
	}
}

func propRules(t *rapid.T) placement.RuleSet {
	n := rapid.IntRange(0, 8).Draw(t, "n")
	rules := make(placement.RuleSet, 0, n)
	for i := 0; i < n; i++ {
		effect := rapid.SampledFrom([]placement.Effect{placement.Allow, placement.Deny}).Draw(t, "effect")
		rule, err := placement.NewPlacementRule("r"+string(rune('a'+i)), rapid.SampledFrom(propTypes).Draw(t, "type"), effect, propPredicate(t))
		if err != nil {
			t.Fatalf("NewPlacementRule: %v", err)
		}
		rules = append(rules, rule)
	}
	return rules
}

// propExpectedLegal is the documented semantics written from the rule text, not from the code: Deny wins; a
// zone with any matching Allow rule is an allow-list; otherwise the placement is permitted.
func propExpectedLegal(rules placement.RuleSet, lt string, attrs placement.ZoneAttributes) bool {
	allowList, named := false, false
	for _, r := range rules {
		if !r.Predicate().Matches(attrs) {
			continue
		}
		if r.Effect() == placement.Deny && r.LocationType() == lt {
			return false
		}
		if r.Effect() == placement.Allow {
			allowList = true
			named = named || r.LocationType() == lt
		}
	}
	return !allowList || named
}

// TestRuleSetCheckProp: Check agrees with the documented semantics for any rule set; refusals name the
// sentinel; the verdict does not depend on rule order; adding a Deny for the type that matches the zone
// always refuses it; adding an Allow for it never turns a legal placement into a refused one.
func TestRuleSetCheckProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rules, attrs := propRules(t), propAttrs(t)
		lt := rapid.SampledFrom(propTypes).Draw(t, "locationType")

		err := rules.Check(lt, attrs)
		legal := propExpectedLegal(rules, lt, attrs)
		if (err == nil) != legal {
			t.Fatalf("Check(%s) = %v, documented semantics say legal=%v (rules %v)", lt, err, legal, rules)
		}
		if err != nil && !errors.Is(err, placement.ErrPlacementRuleViolated) {
			t.Fatalf("Check refused without the sentinel: %v", err)
		}

		shuffled := placement.RuleSet(rapid.Permutation([]placement.PlacementRule(rules)).Draw(t, "order"))
		if (shuffled.Check(lt, attrs) == nil) != legal {
			t.Fatalf("verdict changed when the rules were reordered")
		}

		pred, err := placement.NewZonePredicate(attrs.ZoneCode, "", nil)
		if err != nil {
			t.Fatalf("NewZonePredicate: %v", err)
		}
		deny, _ := placement.NewPlacementRule("deny", lt, placement.Deny, pred)
		if append(rules[:len(rules):len(rules)], deny).Check(lt, attrs) == nil {
			t.Fatalf("a matching Deny for %s did not refuse it", lt)
		}
		allow, _ := placement.NewPlacementRule("allow", lt, placement.Allow, pred)
		if legal && append(rules[:len(rules):len(rules)], allow).Check(lt, attrs) != nil {
			t.Fatalf("adding an Allow for %s refused a legal placement", lt)
		}
	})
}
