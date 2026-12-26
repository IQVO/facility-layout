package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/claudioed/facility-layout/internal/application/errdesc"
	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/placement"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/site"
	"github.com/claudioed/facility-layout/internal/domain/slot"
	"github.com/claudioed/facility-layout/internal/domain/structure"
	"github.com/claudioed/facility-layout/internal/domain/travel"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

// Fleet tool-error convention (ADR-0033). A tool error is "<slug>: <detail>":
// the slug is the stable problem-type slug the REST adapter reports for the
// same condition (the last segment of its RFC 7807 "type" URI,
// internal/adapters/inbound/http/errors.go), so a caller can tell a rejection
// of its input from an internal failure without parsing prose. Anything that
// is not a typed domain error becomes `internal-error` and its detail is
// withheld. Success payloads are unchanged.

// Slugs the tools raise for their own argument checks, where no domain
// sentinel is involved. Each is a slug REST also uses.
const (
	slugInvalidSiteCode       = "invalid-site-code"
	slugInvalidZoneCode       = "invalid-zone-code"
	slugAlreadyDecommissioned = "already-decommissioned"
	slugMalformedLocationCode = "malformed-location-code"
	slugInvalidAisleCode      = "invalid-aisle-code"
	slugInvalidLocationType   = "invalid-location-type"
	slugMissingLocationCode   = "missing-location-code"
	slugInvalidReportQuery    = "invalid-report-query"
	slugInternalError         = "internal-error"
)

// internalErrorDetail is all a caller learns about an unmapped error.
const internalErrorDetail = "an unexpected internal error occurred"

type errorEntry struct {
	target error
	slug   string
}

// errorCatalog maps each typed domain/application error to its REST slug. It
// mirrors the REST table one-for-one (TestSlugTableMatchesRESTOneForOne fails
// when the two drift); only the two sentinels REST raises while decoding a
// request body are absent, since no tool decodes one.
var errorCatalog = []errorEntry{
	// 404 Not Found: the named resource does not exist.
	{usecases.ErrSiteNotFound, "site-not-found"},
	{usecases.ErrZoneNotFound, "zone-not-found"},
	{usecases.ErrAisleNotFound, "aisle-not-found"},
	{usecases.ErrLocationSlotNotFound, "location-slot-not-found"},
	{usecases.ErrLocationTypeNotFound, "location-type-not-found"},
	{usecases.ErrPlacementRuleNotFound, "placement-rule-not-found"},

	// 409 Conflict: a code already taken.
	{usecases.ErrDuplicateSite, "duplicate-site-code"},
	{usecases.ErrDuplicateZone, "duplicate-zone"},
	{usecases.ErrDuplicateAisle, "duplicate-aisle"},
	{usecases.ErrDuplicateLocationType, "duplicate-location-type"},
	{usecases.ErrDuplicatePlacementRule, "duplicate-placement-rule"},
	{usecases.ErrDuplicateLocationCode, "duplicate-location-code"},
	{usecases.ErrAutomatedStorageAlreadyInAisle, "automated-storage-already-in-aisle"},
	{usecases.ErrGLNAlreadyAssigned, "gln-already-assigned"},
	{usecases.ErrDuplicateFixedStructure, "duplicate-fixed-structure"},
	{usecases.ErrDuplicateCrossAisle, "duplicate-cross-aisle"},

	// 409 Conflict: a parent that exists but is no longer Active.
	{usecases.ErrSiteNotActive, "site-not-active"},
	{site.ErrSiteDecommissioned, "site-not-active"},
	{usecases.ErrZoneNotActive, "zone-not-active"},
	{usecases.ErrAisleNotActive, "aisle-not-active"},

	// 409 Conflict: already decommissioned.
	{aisle.ErrAlreadyDecommissioned, slugAlreadyDecommissioned},
	{aisle.ErrAisleDecommissioned, slugAlreadyDecommissioned},
	{aisle.ErrCrossAisleAlreadyDecommissioned, slugAlreadyDecommissioned},
	{site.ErrAlreadyDecommissioned, slugAlreadyDecommissioned},
	{zone.ErrAlreadyDecommissioned, slugAlreadyDecommissioned},
	{zone.ErrZoneDecommissioned, slugAlreadyDecommissioned},
	{slot.ErrAlreadyDecommissioned, slugAlreadyDecommissioned},
	{slot.ErrSlotDecommissioned, slugAlreadyDecommissioned},

	// 409 Conflict: optimistic-concurrency guard (ADR-0025)
	{ports.ErrConcurrentModification, "concurrent-modification"},

	// 422 Unprocessable Entity: semantically invalid values and rule
	{placement.ErrPlacementRuleViolated, "placement-rule-violated"},
	{shared.ErrInvalidMaxWeight, "invalid-max-weight"},
	{shared.ErrInvalidMaxVolume, "invalid-max-volume"},
	{shared.ErrUnknownTemperatureClass, "unknown-temperature-class"},
	{shared.ErrUnknownDirection, "unknown-direction"},
	{shared.ErrUnknownHandlingUnit, "unknown-handling-unit"},
	{shared.ErrUnknownTrafficMode, "unknown-traffic-mode"},
	{shared.ErrUnknownAccessClass, "unknown-access-class"},
	{aisle.ErrInvalidLevelAccess, "invalid-level-access"},
	{shared.ErrUnknownOutOfServiceReason, "unknown-out-of-service-reason"},
	{shared.ErrExpectedBackNotAfterNow, "expected-back-not-after-now"},
	{slot.ErrAlreadyOutOfService, "already-out-of-service"},
	{slot.ErrNotOutOfService, "not-out-of-service"},
	{shared.ErrInvalidGLN, "invalid-gln"},
	{shared.ErrUnknownSpotKind, "unknown-spot-kind"},
	{slot.ErrSpotKindNotAllowed, "spot-kind-not-allowed"},
	{shared.ErrUnknownStatus, "unknown-status"},
	{shared.ErrInvalidZ, "invalid-z"},
	{shared.ErrInvalidDimensions, "invalid-dimensions"},
	{shared.ErrSegmentEndpointsNotReal, "segment-endpoints-not-real"},
	{shared.ErrSegmentStartEndEqual, "segment-start-end-equal"},
	{placement.ErrUnknownEffect, "unknown-placement-effect"},
	{placement.ErrEmptyPredicate, "empty-zone-predicate"},
	{placement.ErrUnknownLocationRole, "unknown-location-role"},
	{placement.ErrLocationTypeRoleMismatch, "location-type-role-mismatch"},
	{usecases.ErrAsrsPortWithoutAutomatedStorage, "asrs-port-without-automated-storage"},
	{site.ErrInvalidSiteRole, "invalid-site-role"},
	{slot.ErrUnknownDockFlow, "unknown-dock-flow"},
	{slot.ErrUnknownActivity, "unknown-activity"},
	{slot.ErrDockFlowRequired, "dock-flow-required"},
	{slot.ErrWorkCenterActivitiesRequired, "work-center-activities-required"},
	{slot.ErrFunctionalAttributesNotAllowed, "functional-attributes-not-allowed"},
	{slot.ErrNegativePickSequence, "negative-pick-sequence"},
	{aisle.ErrNegativeSequenceHint, "negative-sequence-hint"},
	{slot.ErrZoneMismatch, "zone-mismatch"},
	{structure.ErrUnknownKind, "unknown-fixed-structure-kind"},
	{structure.ErrEmptyFootprint, "empty-fixed-structure-footprint"},
	{aisle.ErrCrossAisleSameAisle, "cross-aisle-same-aisle"},
	{usecases.ErrCrossAisleAisleMismatch, "cross-aisle-aisle-mismatch"},
	{usecases.ErrNoRouteBetweenZones, "no-route-between-zones"},
	{travel.ErrNoRoute, "no-route"},
	{travel.ErrUnknownNode, "unknown-travel-waypoint"},
	{zone.ErrInvalidPitch, "invalid-pitch"},

	// 400 Bad Request: malformed input.
	{shared.ErrMalformedLocationCode, slugMalformedLocationCode},
	{shared.ErrEmptyLocationSegment, slugMalformedLocationCode},
	{shared.ErrInvalidLocationSegment, slugMalformedLocationCode},
	{site.ErrEmptySiteCode, slugInvalidSiteCode},
	{site.ErrInvalidSiteCode, slugInvalidSiteCode},
	{zone.ErrEmptySiteCode, slugInvalidSiteCode},
	{site.ErrEmptySiteName, "empty-site-name"},
	{zone.ErrEmptyAreaCode, slugInvalidZoneCode},
	{zone.ErrEmptyZoneCode, slugInvalidZoneCode},
	{zone.ErrInvalidCode, slugInvalidZoneCode},
	{aisle.ErrEmptyZoneID, slugInvalidAisleCode},
	{aisle.ErrEmptyAisleCode, slugInvalidAisleCode},
	{aisle.ErrInvalidAisleCode, slugInvalidAisleCode},
	{placement.ErrEmptyLocationTypeName, slugInvalidLocationType},
	{placement.ErrEmptyRuleID, "empty-placement-rule-id"},
	{placement.ErrEmptyRuleLocationType, slugInvalidLocationType},
	{slot.ErrMissingLocationCode, "missing-location-code"},
	{slot.ErrMissingLocationType, slugInvalidLocationType},
	{structure.ErrEmptyID, "empty-fixed-structure-id"},
	{structure.ErrEmptySiteCode, "empty-fixed-structure-site-code"},
	{structure.ErrEmptyLabel, "empty-fixed-structure-label"},
	{structure.ErrEmptyKind, "empty-fixed-structure-kind"},
	{aisle.ErrCrossAisleEmptyZoneID, "empty-cross-aisle-zone-id"},
	{aisle.ErrCrossAisleEmptyFromAisle, "empty-cross-aisle-from-aisle"},
	{aisle.ErrCrossAisleEmptyToAisle, "empty-cross-aisle-to-aisle"},
	{aisle.ErrCrossAisleEmptyBay, "empty-cross-aisle-bay"},
	{usecases.ErrEmptyImport, "empty-import"},
}

// slugFor returns the REST slug for a typed domain error. ok is false for an
// untyped error.
func slugFor(err error) (slug string, ok bool) {
	for _, entry := range errorCatalog {
		if errors.Is(err, entry.target) {
			return entry.slug, true
		}
	}
	return "", false
}

// toolError is a tool-level error already in "<slug>: <detail>" form.
type toolError struct {
	slug   string
	detail string
}

func (e *toolError) Error() string { return fmt.Sprintf("%s: %s", e.slug, e.detail) }

// newToolError builds a tool-level error "<slug>: <detail>". Returned from a
// handler it becomes an isError tool result, never a transport failure.
func newToolError(slug, detail string) error {
	return &toolError{slug: slug, detail: detail}
}

// mapError turns a handler error into the error the caller sees. An error
// already built by newToolError passes through; a typed domain error is prefixed
// with its REST slug and keeps its message; anything else is logged and
// reported generically so infrastructure details (DSNs, SQL) never reach the
// model. A nil error stays nil.
func mapError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var te *toolError
	if errors.As(err, &te) {
		return te
	}
	if slug, ok := slugFor(err); ok {
		return newToolError(slug, err.Error())
	}
	slog.ErrorContext(ctx, "mcp tool failed with an unexpected error", "error", logReplacer.Replace(errdesc.Safe(err)))
	return newToolError(slugInternalError, internalErrorDetail)
}
