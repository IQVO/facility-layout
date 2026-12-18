package memory

import (
	"context"
	"sort"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// ListLegacyOutOfService implements ports.LegacyOutOfServiceSource
// (ADR-0053): slots UnderMaintenance with no recorded period (they read as
// reason OTHER with an unknown start), ordered by code, strictly after
// afterCode, at most limit of them.
func (r *SlotRepo) ListLegacyOutOfService(_ context.Context, afterCode string, limit int) ([]shared.LocationCode, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	codes := make([]shared.LocationCode, 0)
	for key, s := range r.slots {
		period, out := s.OutOfService()
		if out && period.Since.IsZero() && key > afterCode {
			codes = append(codes, s.Code())
		}
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i].String() < codes[j].String() })
	if limit > 0 && len(codes) > limit {
		codes = codes[:limit]
	}
	return codes, nil
}
