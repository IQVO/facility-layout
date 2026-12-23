package features_test

// Step definitions for features/aisle_access_profile.feature (ADR 0054): the
// published AisleAccessProfileDeclared events are asserted on their WIRE data,
// so an omitted optional field is checked as omitted and a level of the
// levelAccess map is read by its key.

import (
	"fmt"

	"github.com/cucumber/godog"
)

func (w *world) theLastEventHasLevelAccess(name, level, want string) error {
	data, err := w.lastEventData(name)
	if err != nil {
		return err
	}
	levels, ok := data["levelAccess"].(map[string]any)
	if !ok {
		return fmt.Errorf("last %s has no levelAccess object: %v", name, data)
	}
	if got, ok := levels[level]; !ok || fmt.Sprint(got) != want {
		return fmt.Errorf("last %s: levelAccess[%q] = %v (present=%v), want %q", name, level, got, ok, want)
	}
	return nil
}

func (w *world) registerAccessProfileSteps(sc *godog.ScenarioContext) {
	sc.Step(`^the last "([^"]*)" domain event has the level access "([^"]*)" equal to "([^"]*)"$`, w.theLastEventHasLevelAccess)
}
