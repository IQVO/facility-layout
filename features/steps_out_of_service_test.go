package features_test

import (
	"context"
	"fmt"
	"net/http"

	"github.com/cucumber/godog"
)

// registerOutOfServiceSteps adds the steps of location_out_of_service.feature
// (ADR-0052).
func (w *world) registerOutOfServiceSteps(sc *godog.ScenarioContext) {
	sc.Step(`^the LocationSlot "([^"]*)" has been taken out of service for "([^"]*)"$`, w.theSlotHasBeenTakenOutOfService)
	sc.Step(`^the response has the field "([^"]*)"$`, w.theResponseHasTheField)
}

// theSlotHasBeenTakenOutOfService takes a slot out of service through the
// REST command, as an operator would, and fails the scenario if the command
// did not answer 200. It does not touch the recorded "last response".
func (w *world) theSlotHasBeenTakenOutOfService(ctx context.Context, locationCode, reason string) error {
	status, body, _, err := w.call(ctx, http.MethodPost, "/locations/"+locationCode+"/out-of-service-periods",
		map[string]any{"reason": reason})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("taking %s out of service answered %d: %s", locationCode, status, body)
	}
	return nil
}

// theResponseHasTheField checks a (dotted) field is present, whatever its
// value: for an instant the scenario cannot predict, such as a since stamped
// by the clock.
func (w *world) theResponseHasTheField(path string) error {
	_, ok, err := w.jsonAt(path)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("response has no field %q: %s", path, w.body)
	}
	return nil
}
