package cloudevents_test

import (
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// TestWireData_ReturnedToServiceOmitsAnUnknownStart pins that a slot stored
// UnderMaintenance before periods were recorded returns with reason OTHER
// and no outOfServiceSince on the wire (never the zero instant).
func TestWireData_ReturnedToServiceOmitsAnUnknownStart(t *testing.T) {
	at := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	code, err := shared.ParseLocationCode("WH1-STOR-AMB-A07-03-02-B")
	if err != nil {
		t.Fatal(err)
	}
	e := shared.NewLocationSlotReturnedToService(at, code, shared.OutOfService{Reason: shared.OutOfServiceOther})
	decoded, payload := marshalWire(t, e)
	if _, ok := decoded["outOfServiceSince"]; ok {
		t.Fatalf("an unknown start must be omitted: %s", payload)
	}
	if decoded["reason"] != "OTHER" || decoded["returnedAt"] != "2026-12-13T09:30:00Z" {
		t.Fatalf("payload = %s", payload)
	}
}
