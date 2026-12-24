---
id: 0052-location-out-of-service
title: "52. A location can be taken out of service for a while and returned; decommission stays one-way"
sidebar_label: 52. Location out of service
sidebar_position: 52
description: "ADR 0052 — A coded location (storage slot, dock door) can be taken out of service: Active -> UnderMaintenance with a recorded period (reason REPAIR|CLEANING|DAMAGE|INSPECTION|OTHER, since, optional expectedBackAt), and returned: UnderMaintenance -> Active. Two transition resources, two new events, nullable period columns. Decommission stays one-way (ADR 0005)."
---

# 52. A location can be taken out of service for a while and returned; decommission stays one-way

## Status

**Accepted** (2026-12-13). Builds on [ADR 0005](./0005-one-way-decommission.md)
without amending it: decommission stays one-way. Reuses the CloudEvents
envelope of [ADR 0024](./0024-cloudevents-mandatory-envelope.md), the
transition-resource style of [ADR 0044](./0044-adopt-fleet-rest-api-guideline.md)
and the replay classes of [ADR 0046](./0046-idempotency-replay-classes.md).

## Context

A rack beam is damaged, a spill is being cleaned, a dock leveller waits for a
repair: the location exists and will come back, but takes no work for a
while. Until now the only lifecycle command was `DecommissionLocationSlot`,
which is one-way on purpose (ADR 0005): a retired location is physically
gone, and consumers act on it irreversibly (inventory-storage evicts the
slot from its cache; yard-management moves trailers off a retired spot). The
only way to model "out for a while" was therefore a retirement, followed by a
re-registration that ADR 0005 forbids.

The lifecycle `Status` already had a value for this, `UnderMaintenance`, in
the published REST enum since v1. ADR 0005 kept it as a legal persisted state
that no use case set.

## Decision

1. **One representation.** Taking a location out of service moves its
   `Status` from `Active` to `UnderMaintenance` and records the period:
   `reason` (closed: `REPAIR | CLEANING | DAMAGE | INSPECTION | OTHER`),
   `since` (now) and an optional `expectedBackAt` strictly after now.
   Returning it moves `UnderMaintenance` back to `Active` and clears the
   period. The period exists exactly while the status is `UnderMaintenance`.
   A second, separate service flag next to the status was rejected: two
   encodings of "not usable for a while" could disagree, and the status value
   is the one readers already accept.
2. **Decommission is legal from both states and clears the period.** It stays
   one-way (ADR 0005). Retiring an out-of-service location emits
   `LocationSlotDecommissioned` only, with no `LocationSlotReturnedToService`.
3. **Rows stored `UnderMaintenance` before this ADR** (e.g. loaded from an
   external facility-management system) read as out of service with reason
   `OTHER` and an unknown start (no `since`). They return to service the
   same way. Such rows never published a taken fact;
   [ADR 0053](./0053-announce-slots-stored-under-maintenance.md) records
   their period and announces them once, at boot.
4. **REST**: `POST /locations/{locationCode}/out-of-service-periods` with
   body `{reason, expectedBackAt?}`, and
   `POST /locations/{locationCode}/returns-to-service`. Both are transition
   resources like `decommissionings` and take an Idempotency-Key. Both answer
   200 with the location. The location read model gains an optional
   `outOfService {reason, since?, expectedBackAt?}`, present exactly when
   `status` is `UnderMaintenance`. Refusals:
   - `unknown-out-of-service-reason` (422) and `expected-back-not-after-now`
     (422) are FINAL.
   - `already-out-of-service` (409) and `not-out-of-service` (409) are
     RETRYABLE: the other transition makes the same request succeed.
   - `already-decommissioned` (409) is unchanged.
5. **Events**: `LocationSlotTakenOutOfService`
   `{locationCode, reason, since, expectedBackAt?}` and
   `LocationSlotReturnedToService`
   `{locationCode, reason, outOfServiceSince?, returnedAt}`, keyed by
   `locationCode`. They carried `x-no-consumer-reason` until a consumer read
   them. inventory-storage now consumes both (its ADR 0060: no new stock into
   an out-of-service bin), so the reason is gone. Other candidate readers are
   yard-management, slotting and the AMR/AS-RS map. No existing event
   changes, and the status enum gains no value.
6. **Storage**: migration 0016 adds nullable `out_of_service_reason`,
   `out_of_service_since` and `out_of_service_expected_back_at` to
   `location_slots`. Its CHECKs keep the period whole, the reason inside the
   vocabulary, and the period only on an `UnderMaintenance` row.
7. **Scope**: coded locations only. Dock doors are locations with role `Dock`
   (ADR 0016), so they are covered. Aisles are not: the travel graph does not
   read aisle status, so an out-of-service aisle would change nothing a
   reader sees.

## Consequences

- A temporary closure no longer needs a retirement, and ADR 0005's one-way
  rule holds without an exception.
- `expectedBackAt` is an estimate: nothing returns a location automatically
  and nothing flags an overdue return. A sweep would need a reader that acts
  on it.
- Readers that only look at `LocationSlotDecommissioned` (the projector, and
  any consumer that has not adopted the new events) are unaffected: an
  out-of-service location is invisible to them, which is the same as before.
- inventory-storage's REST client reads only
  `/locations/{code}/classification` (hazmat and temperature class), never
  `status`. Its facility cache consumes the two new events instead
  (inventory-storage ADR 0060): in `LOCATION_LOOKUP_MODE=kafka` no new stock
  goes into an out-of-service bin.
