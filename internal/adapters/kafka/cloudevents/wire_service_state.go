package cloudevents

import "time"

// The wire shapes of the reversible service state (ADR-0052). Kept apart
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
	LocationCode      string    `json:"locationCode"`
	Reason            string    `json:"reason"`
	OutOfServiceSince time.Time `json:"outOfServiceSince"`
	ReturnedAt        time.Time `json:"returnedAt"`
}
