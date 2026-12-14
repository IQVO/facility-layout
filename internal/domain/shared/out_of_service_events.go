package shared

import "time"

// LocationSlotTakenOutOfService: a slot (a storage location, a dock door,
// any coded location) stopped taking work for a while (ADR-0052): its
// status moved Active -> UnderMaintenance and it keeps its code;
// LocationSlotReturnedToService ends the period (UnderMaintenance ->
// Active). Not a retirement: LocationSlotDecommissioned stays the one-way
// fact (ADR-0005). It lives in its own file because events.go sits near
// the fleet's 300 code-line cap for a production file.
type LocationSlotTakenOutOfService struct {
	base
	LocationCode string
	Reason       OutOfServiceReason
	Since        time.Time
	// ExpectedBackAt is nil when no estimate was given.
	ExpectedBackAt *time.Time
}

// NewLocationSlotTakenOutOfService builds a LocationSlotTakenOutOfService
// event from the slot's new out-of-service record.
func NewLocationSlotTakenOutOfService(occurredAt time.Time, code LocationCode, record OutOfService) LocationSlotTakenOutOfService {
	record = record.Copy()
	return LocationSlotTakenOutOfService{
		base:           newBase("locationslot", "LocationSlotTakenOutOfService", occurredAt),
		LocationCode:   code.String(),
		Reason:         record.Reason,
		Since:          record.Since,
		ExpectedBackAt: record.ExpectedBackAt,
	}
}

// LocationSlotReturnedToService: a slot that was out of service takes work
// again (ADR-0052). It carries the reason and start of the period it ends;
// OutOfServiceSince is the zero time for a slot stored UnderMaintenance
// before periods were recorded (reason OTHER, start unknown).
type LocationSlotReturnedToService struct {
	base
	LocationCode      string
	Reason            OutOfServiceReason
	OutOfServiceSince time.Time
	ReturnedAt        time.Time
}

// NewLocationSlotReturnedToService builds a LocationSlotReturnedToService
// event from the record the slot held until now; ReturnedAt equals the
// occurrence instant.
func NewLocationSlotReturnedToService(occurredAt time.Time, code LocationCode, ended OutOfService) LocationSlotReturnedToService {
	return LocationSlotReturnedToService{
		base:              newBase("locationslot", "LocationSlotReturnedToService", occurredAt),
		LocationCode:      code.String(),
		Reason:            ended.Reason,
		OutOfServiceSince: ended.Since,
		ReturnedAt:        occurredAt,
	}
}
