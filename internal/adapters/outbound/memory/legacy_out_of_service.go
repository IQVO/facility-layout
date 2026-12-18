package memory

import (
	"context"
	"sort"
)

// ListLegacyOutOfService implements ports.LegacyOutOfServiceSource
// (ADR-0053): slots UnderMaintenance with no recorded period (they read as
// reason OTHER with an unknown start), ordered by code, strictly after
// afterCode, at most limit of them, as stored codes.
func (r *SlotRepo) ListLegacyOutOfService(_ context.Context, afterCode string, limit int) ([]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	codes := make([]string, 0)
	for key, s := range r.slots {
		period, out := s.OutOfService()
		if out && period.Since.IsZero() && key > afterCode {
			codes = append(codes, key)
		}
	}
	sort.Strings(codes)
	if limit > 0 && len(codes) > limit {
		codes = codes[:limit]
	}
	return codes, nil
}
