---
id: 0049-zone-traffic-mode
title: "49. A zone declares who may work in it: PEDESTRIAN, ROBOT_ONLY or SHARED"
sidebar_label: 49. Zone traffic mode
sidebar_position: 49
description: "ADR 0049 — Zone gains an optional traffic mode: PEDESTRIAN (the default and what every zone means today), ROBOT_ONLY or SHARED. Declared with a command after registration (PUT /zones/{zoneId}/traffic-mode), persisted as NOT NULL DEFAULT 'PEDESTRIAN', announced by the new ZoneTrafficModeDeclared event; ZoneRegistered unchanged. Additive in the style of ADR 0040, and none of it a safety function."
---

# 49. A zone declares who may work in it: `PEDESTRIAN`, `ROBOT_ONLY` or `SHARED`

## Status

**Accepted** (2026-12-03). Additive in the style of
[ADR 0040](./0040-slot-handling-unit.md): no existing route, event, field or
column changes meaning. Reuses the CloudEvents envelope of
[ADR 0024](./0024-cloudevents-mandatory-envelope.md) and the Published
Language rules of [ADR 0013](./0013-first-published-language-consumer.md).
Amended 2026-12-03 as the contract was published: the mode is on every zone
read (REST and the read-only agent surfaces), and the event is in the
CloudEvents catalogue (decision 4).

## Context

The warehouse mixes people and mobile robots on one floor. amr-fleet-control's
traffic areas and closures and material-flow-control's area restrictions let
the fleet controller keep robots out of an area and restrict a person's
entry into one — but neither context knows what a zone of the building is
*for*. `facility-layout` is the system of record
for the building's structure, and a zone today carries only its
temperature class and hazmat flag: nothing says whether a zone is a
pick aisle people walk, an AS/RS block robots alone enter, or a shared
dispatch lane.

A consumer that plans a walker's route and a consumer that plans a
robot's route read the same travel graph and cannot tell the two kinds of
zone apart. Every zone that exists today is a zone people work in.

## Decision

1. **Model.** A `Zone` gains an optional `trafficMode`
   (`shared.TrafficMode`): `PEDESTRIAN`, `ROBOT_ONLY` or `SHARED`.
   `PEDESTRIAN` is the default and what every zone means today;
   `ROBOT_ONLY` means a person enters only under an area restriction;
   `SHARED` means people and robots share it under limits. The mode is a
   structural fact about the building, like temperature class, which is
   why it lives here and not in a WCS context. Absence always means
   `PEDESTRIAN`.
2. **Additive.** No existing route, event, field or column changes
   meaning. `ZoneRegistered` is unchanged: a zone is registered
   `PEDESTRIAN` and its mode is declared after. The column is `NOT NULL
   DEFAULT 'PEDESTRIAN'` because absence has exactly one meaning — there
   is no "unknown" mode to preserve, unlike a slot's nullable
   `handlingUnit`.
3. **Command and event.** `DeclareTrafficMode` is a command with an
   event. A decommissioned zone refuses (`zone.ErrZoneDecommissioned`,
   checked first; `409 already-decommissioned`); a value outside the enum is
   `shared.ErrUnknownTrafficMode` (`422 unknown-traffic-mode`); declaring
   the mode the zone already has is a no-op that returns the same mode
   and no error, so the `PUT` is idempotent and writes nothing. A change
   saves the zone and publishes
   `com.warehouse.wms.facility-layout.zone.ZoneTrafficModeDeclared`
   (`dataschema`
   `urn:warehouse:facility-layout:events:ZoneTrafficModeDeclared:v1`) in
   one unit of work, with `data`: `zoneId`, `siteCode`, `trafficMode`,
   `previousTrafficMode`, `declaredAt` (RFC 3339 instant, equal to
   `occurredAt`), keyed and `subject`-ed by `zoneId` so it lands on the
   zone's partition after its `ZoneRegistered`.
4. **REST and read.** `PUT /zones/{zoneId}/traffic-mode` with
   `{"trafficMode": "ROBOT_ONLY"}` declares the mode and returns the zone
   (`200`; `404 zone-not-found`, `409 already-decommissioned`,
   `422 unknown-traffic-mode`). Like the handling-unit `PUT` it
   is naturally idempotent and takes no `Idempotency-Key`. The
   travel-graph read carries the mode and lets a consumer tell a
   walker's route from a robot's. Every zone read does — `GET
   /zones/{zoneId}`, the site's zone list, the site layout and the zone
   grid — and so do the read-only agent surfaces that return a zone (the
   MCP `get_site_layout`, `get_zone_grid` and `get_zone_travel_graph`
   tools and the A2A `site_layout` skill), through the same rule: the
   field is omitted while the zone is `PEDESTRIAN`, so a zone that existed
   before this decision reads exactly as it did. No tool and no skill is
   added: both surfaces stay read-only, and declaring the mode is the REST
   command's job alone. The request body is read like every other route's
   body, through the adapter's one body reader: a property the request
   schema does not describe is ignored, not refused — no request schema of
   this API closes its properties, and strict decoding is a fleet-wide
   decision rather than one route's — while a body that cannot be read
   (empty, not JSON, an array) is `400 malformed-request-body`. The
   command validates the mode itself, so a missing or unknown
   `trafficMode` is `422 unknown-traffic-mode`. The
   event's type is a row of the CloudEvents catalogue
   ([ADR 0024](./0024-cloudevents-mandatory-envelope.md)). No routing
   behaviour changes in this context: it still publishes structure and
   answers distance questions; the fleet controller and material-flow
   control decide who goes where.
5. **Storage.** Migration `0015`: `zones.traffic_mode TEXT NOT NULL
   DEFAULT 'PEDESTRIAN' CHECK (traffic_mode IN ('PEDESTRIAN',
   'ROBOT_ONLY', 'SHARED'))`.

**Non-goal.** None of this is a safety function. A person is protected
by the robot's own safety-rated scanner and stop circuit. "Area cleared"
means "the fleet controller holds no reservation there and sends no
robot there" — nothing more.

## Consequences

- Every zone that existed before this ADR reads `PEDESTRIAN` the moment
  migration `0015` applies: the default backfills the column, and no
  declaration is needed to keep today's meaning.
- Consumers that ignore unknown fields/types are unaffected. The event
  is additive; a consumer that pins this context's AsyncAPI must refresh
  its pin (the fleet's pinned-contract gate compares bytes to live
  develop).
- A consumer keeping a per-zone copy applies last-write-wins per
  `zoneId`: `PEDESTRIAN` from `ZoneRegistered` (implicitly), and every
  `ZoneTrafficModeDeclared` thereafter.
- There is no way to clear a mode; declare another one. A mode is a
  declaration of fact, not a reservation: changing it does not move a
  robot or a person, and nothing in this context reacts to it.
