package shared_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

func TestParseOutOfServiceReason(t *testing.T) {
	for _, ok := range []string{"REPAIR", "CLEANING", "DAMAGE", "INSPECTION", "OTHER"} {
		got, err := shared.ParseOutOfServiceReason(ok)
		if err != nil || string(got) != ok {
			t.Fatalf("%s: got %q, %v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "repair", "MAINTENANCE", " REPAIR"} {
		if _, err := shared.ParseOutOfServiceReason(bad); !errors.Is(err, shared.ErrUnknownOutOfServiceReason) {
			t.Fatalf("%q: err = %v", bad, err)
		}
	}
	if len(shared.OutOfServiceReasons()) != 5 {
		t.Fatalf("exactly five reasons, got %v", shared.OutOfServiceReasons())
	}
}

func TestOutOfServiceEvents(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	back := at.Add(time.Hour)
	code, err := shared.ParseLocationCode("WH1-STOR-AMB-A07-03-02-B")
	if err != nil {
		t.Fatal(err)
	}
	out := shared.NewLocationSlotTakenOutOfService(at, code, shared.OutOfService{Reason: shared.OutOfServiceRepair, Since: at, ExpectedBackAt: &back})
	if out.EventType() != "com.warehouse.wms.facility-layout.locationslot.LocationSlotTakenOutOfService" ||
		out.EventName() != "LocationSlotTakenOutOfService" || !out.OccurredAt().Equal(at) {
		t.Fatalf("event = %+v", out)
	}
	if out.LocationCode != code.String() || out.Reason != shared.OutOfServiceRepair || !out.Since.Equal(at) || !out.ExpectedBackAt.Equal(back) {
		t.Fatalf("payload = %+v", out)
	}
	ret := at.Add(30 * time.Minute)
	back2 := shared.NewLocationSlotReturnedToService(ret, code, shared.OutOfService{Reason: shared.OutOfServiceDamage, Since: at})
	if back2.EventType() != "com.warehouse.wms.facility-layout.locationslot.LocationSlotReturnedToService" ||
		back2.LocationCode != code.String() || back2.Reason != shared.OutOfServiceDamage ||
		!back2.OutOfServiceSince.Equal(at) || !back2.ReturnedAt.Equal(ret) {
		t.Fatalf("event = %+v", back2)
	}
}
