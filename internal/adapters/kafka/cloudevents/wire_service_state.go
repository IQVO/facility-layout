package cloudevents

import "time"

// The wire shapes of the out-of-service period (ADR-0052). Kept apart
// from wire.go, which sits near the fleet's 300 code-line cap.

type locationSlotTakenOutOfServiceData struct {
	wireEnvelope
	LocationCode string    `json:"locationCode"`
	Reason       string    `json:"reason"`
	Since        time.Time `json:"since"`
	// ExpectedBackAt is omitted when no estimate was given.
	ExpectedBackAt *time.Time `json:"expectedBackAt,omitempty"`
}

type locationSlotReturnedToServiceData struct {
	wireEnvelope
	LocationCode string `json:"locationCode"`
	Reason       string `json:"reason"`
	// OutOfServiceSince is omitted when the start is unknown: a slot stored
	// UnderMaintenance before periods were recorded.
	OutOfServiceSince *time.Time `json:"outOfServiceSince,omitempty"`
	ReturnedAt        time.Time  `json:"returnedAt"`
}

// knownInstant maps the zero time (an unknown instant) to nil.
func knownInstant(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}
