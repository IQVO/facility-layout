package shared

import (
	"errors"
	"time"
)

// OutOfServiceReason says why a structure is temporarily out of service
// (ADR-0052). It is a closed vocabulary: a reason outside it is refused.
type OutOfServiceReason string

const (
	// OutOfServiceRepair: the structure is being repaired.
	OutOfServiceRepair OutOfServiceReason = "REPAIR"
	// OutOfServiceCleaning: the structure is being cleaned (a spill, a
	// scheduled deep clean).
	OutOfServiceCleaning OutOfServiceReason = "CLEANING"
	// OutOfServiceDamage: the structure is damaged and waits for a repair
	// (a bent rack beam, a broken dock leveller).
	OutOfServiceDamage OutOfServiceReason = "DAMAGE"
	// OutOfServiceInspection: the structure is closed for an inspection
	// (a rack safety inspection, a certification).
	OutOfServiceInspection OutOfServiceReason = "INSPECTION"
	// OutOfServiceOther: any other temporary reason.
	OutOfServiceOther OutOfServiceReason = "OTHER"
)

var (
	// ErrUnknownOutOfServiceReason is returned for a reason outside the
	// closed vocabulary.
	ErrUnknownOutOfServiceReason = errors.New("out-of-service reason must be one of REPAIR, CLEANING, DAMAGE, INSPECTION, OTHER")
	// ErrExpectedBackNotAfterNow is returned when an expected return instant
	// is not strictly in the future.
	ErrExpectedBackNotAfterNow = errors.New("expectedBackAt must be after the time the structure is taken out of service")
)

// OutOfServiceReasons returns the closed vocabulary, in documentation order.
func OutOfServiceReasons() []OutOfServiceReason {
	return []OutOfServiceReason{OutOfServiceRepair, OutOfServiceCleaning, OutOfServiceDamage, OutOfServiceInspection, OutOfServiceOther}
}

// ParseOutOfServiceReason validates and converts the string form.
func ParseOutOfServiceReason(value string) (OutOfServiceReason, error) {
	for _, reason := range OutOfServiceReasons() {
		if string(reason) == value {
			return reason, nil
		}
	}
	return "", ErrUnknownOutOfServiceReason
}

// OutOfService is the record of a structure's temporary unavailability:
// why, since when, and (optionally) when it is expected back. It is
// separate from the lifecycle Status: an out-of-service structure is still
// Active, and returning it to service is a normal, repeatable transition,
// unlike the one-way Decommission (ADR-0005, ADR-0052).
type OutOfService struct {
	Reason OutOfServiceReason
	Since  time.Time
	// ExpectedBackAt is nil when nobody gave an estimate.
	ExpectedBackAt *time.Time
}

// Copy returns a deep copy, so a caller never aliases the aggregate's own
// expected-back instant.
func (o OutOfService) Copy() OutOfService {
	if o.ExpectedBackAt != nil {
		back := *o.ExpectedBackAt
		o.ExpectedBackAt = &back
	}
	return o
}
