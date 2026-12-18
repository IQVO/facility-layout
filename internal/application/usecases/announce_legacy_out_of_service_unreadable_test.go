package usecases_test

import (
	"context"
	"sort"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/usecases"
)

// pagedLegacySource pages a fixed, sorted list of stored codes by cursor
// and limit, as the repositories do, and records every cursor it is asked.
type pagedLegacySource struct {
	codes   []string
	cursors *[]string
}

func (p pagedLegacySource) ListLegacyOutOfService(_ context.Context, after string, limit int) ([]string, error) {
	*p.cursors = append(*p.cursors, after)
	sorted := append([]string(nil), p.codes...)
	sort.Strings(sorted)
	page := make([]string, 0, limit)
	for _, c := range sorted {
		if c > after && len(page) < limit {
			page = append(page, c)
		}
	}
	return page, nil
}

// TestAnnounceLegacyOutOfServiceSlotsSkipsAndReportsUnreadableCodes: a
// stored code that does not parse is counted (with the first one kept for
// the log), the cursor moves past it even when it fills a page on its own,
// and the readable slots after it are announced. It is not work left
// behind: a retry cannot fix it.
func TestAnnounceLegacyOutOfServiceSlotsSkipsAndReportsUnreadableCodes(t *testing.T) {
	h := newHarness(t)
	h.seedAmbientAisle()
	h.storeUnderMaintenance(legacyA)
	var cursors []string
	uc := h.announcer(1)
	uc.Legacy = pagedLegacySource{codes: []string{"AAA-BROKEN", "AAB-BROKEN-TOO", legacyA}, cursors: &cursors}

	res, err := uc.Execute(h.ctx())
	want := usecases.LegacyOutOfServiceResult{Announced: 1, Unreadable: 2, FirstUnreadable: "AAA-BROKEN"}
	if err != nil || res != want {
		t.Fatalf("run = %+v, %v; want %+v", res, err, want)
	}
	if res.LeftBehind(err) {
		t.Fatal("unreadable codes must not leave work behind")
	}
	if wantCursors := []string{"", "AAA-BROKEN", "AAB-BROKEN-TOO", legacyA}; len(cursors) != len(wantCursors) || cursors[1] != wantCursors[1] || cursors[2] != wantCursors[2] {
		t.Fatalf("cursors = %q, want %q", cursors, wantCursors)
	}
	h.assertAnnouncedOnce(legacyA)
}
