package usecases

import (
	"context"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// LegacyOutOfServiceResult reports what one announcement pass did.
type LegacyOutOfServiceResult struct {
	// Announced is the number of slots that got their period recorded and a
	// LocationSlotTakenOutOfService written.
	Announced int
	// NoLongerQualifies is the number of listed slots that were no longer a
	// legacy one when loaded, or when reloaded after a version conflict:
	// another replica announced them first, or they were returned, retired
	// or deleted. Nothing is left to do for them.
	NoLongerQualifies int
	// Conflicted is the number of slots another writer changed between the
	// read and the write (version guard) that still qualify: work left
	// behind for the next pass.
	Conflicted int
	// Unreadable is the number of listed rows whose stored code no longer
	// parses as a location code. They are skipped (the pass moves past
	// them) and reported, not retried: a retry cannot fix them.
	Unreadable int
	// FirstUnreadable is the first such stored code, for the log.
	FirstUnreadable string
}

// LeftBehind reports whether a pass that returned err left work behind: a
// failure, or a slot that still qualifies after a version conflict. Slots
// that no longer qualify are not work left behind, so the normal first boot
// of several replicas is a clean pass.
func (r LegacyOutOfServiceResult) LeftBehind(err error) bool {
	return err != nil || r.Conflicted > 0
}

// legacyOutcome is what one candidate came to.
type legacyOutcome int

const (
	legacyAnnounced legacyOutcome = iota
	legacyNoLongerQualifies
	legacyConflicted
	legacyFailed
)

// count adds one candidate's outcome to the result.
func (r *LegacyOutOfServiceResult) count(outcome legacyOutcome) {
	switch outcome {
	case legacyAnnounced:
		r.Announced++
	case legacyNoLongerQualifies:
		r.NoLongerQualifies++
	case legacyConflicted:
		r.Conflicted++
	case legacyFailed:
	}
}

// unreadable counts a stored code that does not parse and keeps the first.
func (r *LegacyOutOfServiceResult) unreadable(raw string) {
	if r.Unreadable == 0 {
		r.FirstUnreadable = raw
	}
	r.Unreadable++
}

// afterConflict reloads a slot whose save lost the version guard: when it
// no longer qualifies (the winner announced it, or it was returned), the
// race left nothing to do; otherwise the slot is work for the next pass.
func (uc *AnnounceLegacyOutOfServiceSlots) afterConflict(ctx context.Context, code shared.LocationCode) (legacyOutcome, error) {
	s, err := uc.Slots.FindByCode(ctx, code)
	if err != nil {
		return legacyFailed, err
	}
	if s == nil {
		return legacyNoLongerQualifies, nil
	}
	if period, out := s.OutOfService(); !out || !period.Since.IsZero() {
		return legacyNoLongerQualifies, nil
	}
	return legacyConflicted, nil
}
