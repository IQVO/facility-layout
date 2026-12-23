package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// handleDeclareAisleAccessProfile answers
// PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile (ADR 0054): it
// records how the levels of an aisle are reached and returns the aisle in
// the shape GET /zones/{zoneId}/aisles/{aisleCode} already returns. The body
// is the WHOLE profile, so declaring the profile the aisle has is a no-op and
// an empty object clears it: the PUT is idempotent by nature and takes no
// Idempotency-Key, like the geometry and traffic-mode PUTs. The body is read
// like every other route's (decodeJSON); the command validates the classes
// and the level keys.
func (s *Server) handleDeclareAisleAccessProfile(w http.ResponseWriter, r *http.Request) {
	aisleID := chi.URLParam(r, "zoneId") + "-" + chi.URLParam(r, "aisleCode")
	var req declareAccessProfileRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	profile := aisle.AccessProfile{Default: shared.AccessClass(req.AccessClass)}
	if len(req.LevelAccess) > 0 {
		profile.Levels = make(map[string]shared.AccessClass, len(req.LevelAccess))
		for level, class := range req.LevelAccess {
			profile.Levels[level] = shared.AccessClass(class)
		}
	}
	updated, err := s.DeclareAisleAccessProfile.Execute(r.Context(), aisleID, profile)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAisleResponse(updated))
}
