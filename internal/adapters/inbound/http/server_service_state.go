package http

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/slot"
)

// The out-of-service transition resources of a slot (ADR-0052), in the
// style of POST /locations/{locationCode}/decommissionings (guideline
// 1.3 d, ADR-0044): POST .../out-of-service-periods moves an Active slot to
// UnderMaintenance with a recorded period, POST .../returns-to-service moves
// it back. Both take an Idempotency-Key and answer 200 with the slot.

// takeOutOfServiceRequest is the body of POST
// /locations/{locationCode}/out-of-service-periods.
type takeOutOfServiceRequest struct {
	Reason         string     `json:"reason"`
	ExpectedBackAt *time.Time `json:"expectedBackAt,omitempty"`
}

// outOfServiceResponse is the optional outOfService object of a slot read
// model: present exactly when the slot's status is UnderMaintenance. since
// is omitted when unknown (a slot stored UnderMaintenance before periods
// were recorded, whose reason reads OTHER).
type outOfServiceResponse struct {
	Reason         string     `json:"reason"`
	Since          *time.Time `json:"since,omitempty"`
	ExpectedBackAt *time.Time `json:"expectedBackAt,omitempty"`
}

// toOutOfServiceResponse maps the slot's period, or nil when it has none.
func toOutOfServiceResponse(s *slot.LocationSlot) *outOfServiceResponse {
	period, out := s.OutOfService()
	if !out {
		return nil
	}
	resp := &outOfServiceResponse{Reason: string(period.Reason), ExpectedBackAt: period.ExpectedBackAt}
	if !period.Since.IsZero() {
		since := period.Since
		resp.Since = &since
	}
	return resp
}

// mountOutOfServiceTransitions mounts both transitions on r, which the
// router has already wrapped with the Idempotency-Key middleware.
func (s *Server) mountOutOfServiceTransitions(r chi.Router) {
	r.Post("/{locationCode}/out-of-service-periods", s.handleTakeLocationOutOfService)
	r.Post("/{locationCode}/returns-to-service", s.handleReturnLocationToService)
}

func (s *Server) handleTakeLocationOutOfService(w http.ResponseWriter, r *http.Request) {
	code, err := shared.ParseLocationCode(chi.URLParam(r, "locationCode"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req takeOutOfServiceRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	updated, err := s.TakeLocationOutOfService.Execute(r.Context(), code, req.Reason, req.ExpectedBackAt)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLocationSlotResponse(updated))
}

func (s *Server) handleReturnLocationToService(w http.ResponseWriter, r *http.Request) {
	code, err := shared.ParseLocationCode(chi.URLParam(r, "locationCode"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	updated, err := s.ReturnLocationToService.Execute(r.Context(), code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLocationSlotResponse(updated))
}
