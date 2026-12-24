---
id: use-cases
title: Application use cases
sidebar_label: Use cases
---

# Application use cases

Every use case lives in `internal/application/usecases` and is wired once in
the composition roots (`cmd/facility/main.go` `newServer`, and
`cmd/mcp/main.go` for the read subset). No use case is Kafka-triggered:
facility-layout consumes no topic in its OLTP path. One use case is
timer-driven, `PublishSiteCapabilityHeartbeats`, run by the loop in
`internal/adapters/inbound/heartbeat/heartbeat.go` (see
[Scheduled](#scheduled-timer-not-a-route)). The other background work (outbox
relay, housekeeping sweeper, analytics projection) lives in adapters, not in
use cases.

Writes run inside `atomically(ctx, UnitOfWork, …)`. Each write saves the
aggregate and enqueues its event(s) into `outbox_events` in one transaction
(ADR-0018). The `UnitOfWork` field is nil only in unit tests on in-memory test
doubles, where the two steps run back to back; no binary builds a use case that
way (Postgres and Kafka are the only runtime, ADR 0039). Every event below is
published to **both** `warehouse.facility.events` and
`warehouse.facility.analytics` with the CloudEvents type
`com.warehouse.wms.facility-layout.<entity>.<EventName>` (ADR-0024).

## Commands (write use cases)

| Use case | Trigger | Inputs | Invariants checked (→ problem slug) | Event raised |
|---|---|---|---|---|
| `RegisterSite` | `POST /sites` (Idempotency-Key) | `siteCode`, `name` | valid site code (`invalid-site-code`); unique code (`duplicate-site-code`) | `SiteRegistered` (`…site.SiteRegistered`) |
| `RegisterZone` | `POST /sites/{siteCode}/zones` (Idempotency-Key) | site code, area code, zone code, temperature class, hazmat, optional `bayPitchM`/`levelPitchM` | site exists (`site-not-found`) and is active (`site-not-active`); valid codes; known temperature class; pitches both-or-neither and > 0 (`invalid-pitch`); unique zone (`duplicate-zone`) | `ZoneRegistered` |
| `RegisterAisle` | `POST /zones/{zoneId}/aisles` (Idempotency-Key) | zone id, aisle code, sequence hint, direction | zone exists and is active; sequence hint ≥ 0; known direction; unique aisle in the zone (`duplicate-aisle`) | `AisleRegistered` |
| `RegisterLocationType` | `POST /location-types` (Idempotency-Key) | name, role (default `Storage`), default capacity | known role (`unknown-location-role`); capacity required (> 0) for roles that require it (Storage, Staging, Drop, Consolidation), optional for Dock/Yard/WorkCenter/QC/Shipping (may be absent); unique name (`duplicate-location-type`) | `LocationTypeRegistered` |
| `DefinePlacementRule` | `POST /placement-rules` (Idempotency-Key) | rule id, location type, effect, zone predicate | location type exists (`location-type-not-found`); known effect (`unknown-placement-effect`); predicate constrains something (`empty-zone-predicate`); unique id (`duplicate-placement-rule`) | `PlacementRuleDefined` |
| `RegisterLocationSlot` | `POST /locations` (Idempotency-Key); also called once per row by `ImportFacilityLayout` | location code, location type, optional capacity override, `dockFlow`, `activities` | well-formed code (`malformed-location-code`); site, zone and aisle exist and are active; location type exists; code unique (`duplicate-location-code`); **placement rules evaluated at registration** (`placement-rule-violated`, ADR-0003); Dock needs `dockFlow`, WorkCenter needs ≥ 1 activity, others none (ADR-0016) | `LocationSlotRegistered`. Records `facility.location_slot.registrations{outcome}`. |
| `DecommissionLocationSlot` | `POST /locations/{locationCode}/decommissionings` (Idempotency-Key, ADR-0044) | location code | slot exists (`location-slot-not-found`); not already decommissioned (`already-decommissioned`, one-way per ADR-0005); version check (`concurrent-modification`, ADR-0025) | `LocationSlotDecommissioned` |
| `TakeLocationOutOfService` | `POST /locations/{locationCode}/out-of-service-periods` (Idempotency-Key) | location code, `reason`, optional `expectedBackAt` | reason in `REPAIR`/`CLEANING`/`DAMAGE`/`INSPECTION`/`OTHER` (`unknown-out-of-service-reason`); slot exists (`location-slot-not-found`); not decommissioned (`already-decommissioned`); not already out (`already-out-of-service`); `expectedBackAt` after now (`expected-back-not-after-now`); version check (`concurrent-modification`). Active -> UnderMaintenance with the period (ADR-0052) | `LocationSlotTakenOutOfService` |
| `ReturnLocationToService` | `POST /locations/{locationCode}/returns-to-service` (Idempotency-Key) | location code | slot exists; not decommissioned (`already-decommissioned`); out of service (`not-out-of-service`); version check. UnderMaintenance -> Active, period cleared (ADR-0052) | `LocationSlotReturnedToService` |
| `AnnounceLegacyOutOfServiceSlots` | none: a one-shot boot step of `facility` (`internal/adapters/inbound/backfill`) | none | candidates are slots `UnderMaintenance` with no recorded period, paged by code; each is re-checked on the aggregate (`RecordLegacyOutOfServicePeriod`); version check (`concurrent-modification`: the slot is reloaded; one that no longer qualifies, announced by another replica or returned, is done, one that still qualifies is retried by the next pass). Records reason `OTHER`, `since` = now, no expected return, in one unit of work with the event; a second run writes nothing (ADR-0053) | `LocationSlotTakenOutOfService` |
| `ImportFacilityLayout` | `POST /location-imports` (Idempotency-Key, ADR-0044) | rows of site/area/zone/aisle/bay/level/position plus location type, optional functional attributes, capacity and geometry | non-empty (`empty-import`). Each row is processed independently, not as one transaction: it creates missing site, zone and aisle parents (it never mutates existing ones; inactive parents reject the row) and each step (parent, slot, geometry) commits in its own unit of work, so a row refused at the slot step keeps the parents it created. Each row then runs `RegisterLocationSlot` and, if X/Y/Z are given, `SetLocationGeometry`. **Partial success**: one bad row does not abort the rest (ADR-0006). | Per row: `SiteRegistered`/`ZoneRegistered`/`AisleRegistered` for new parents, `LocationSlotRegistered`, optionally `LocationGeometryUpdated`. Then exactly one `FacilityLayoutImported` with `rowsSubmitted`, `slotsImported` and `rowsRejected`. |
| `SetLocationGeometry` | `PUT /locations/{locationCode}/geometry` | position (x, y, z), dimensions (w, d, h), optional pick sequence | slot exists; z ≥ 0 (`invalid-z`); dimensions > 0 (`invalid-dimensions`); pick sequence ≥ 0; slot version check (`concurrent-modification`) | `LocationGeometryUpdated` |
| `SetAisleGeometry` | `PUT /zones/{zoneId}/aisles/{aisleCode}/geometry` | centreline segment | aisle exists; both endpoints real (`segment-endpoints-not-real`); start ≠ end (`segment-start-end-equal`) | `AisleGeometryUpdated` |
| `RegisterFixedStructure` | `POST /sites/{siteCode}/structures` (Idempotency-Key) | id, site code, kind, footprint, label | site exists; known kind (`unknown-fixed-structure-kind`); real footprint (`empty-fixed-structure-footprint`); unique id | `FixedStructureRegistered` |
| `RegisterCrossAisle` | `POST /zones/{zoneId}/cross-aisles` (Idempotency-Key) | zone id, from aisle, to aisle, at bay | zone exists; both aisles belong to the zone (`cross-aisle-aisle-mismatch`); distinct aisles (`cross-aisle-same-aisle`); unique (`duplicate-cross-aisle`) | `CrossAisleRegistered` |
| `ChangeSiteTransferCapability` | `PUT /sites/{siteCode}/transfer-capability` (no Idempotency-Key: a repeat is a no-op) | site code, `transferOriginEnabled`, `transferDestinationEnabled` (both required, `missing-transfer-capability-field`) | site exists (`site-not-found`); site active (`site-not-active`); site version check (`concurrent-modification`, ADR-0025 extended by ADR-0035). An identical snapshot after revision 1 saves and publishes nothing. | `SiteCapabilityChanged` with the new per-site `capability_revision` (1, 2, 3, …) |
| `ChangeSiteRole` | `PUT /sites/{siteCode}/role` (no Idempotency-Key: a repeat is a no-op) | site code, `siteRole` (required; one of the 15 roles, never `UNSPECIFIED`: `invalid-site-role`) | site exists (`site-not-found`); site active (`site-not-active`); site version check (`concurrent-modification`). The current role saves and publishes nothing; the transfer capability is never touched ([ADR-0037](../adr/0037-site-role-and-siterolechanged-cloudevents.md)). | `SiteRoleChanged` (`siteRole`, `previousSiteRole`) |
| `DeclareZoneTrafficMode` | `PUT /zones/{zoneId}/traffic-mode` (no Idempotency-Key: declaring the current mode is a no-op) | zone id, `trafficMode` (required; one of `PEDESTRIAN`, `ROBOT_ONLY`, `SHARED`: `unknown-traffic-mode`) | zone exists (`zone-not-found`); not decommissioned (`already-decommissioned`, checked first). The current mode saves and publishes nothing; the body is read like every other route's, so an unreadable body is `malformed-request-body` and a missing or unknown mode is `unknown-traffic-mode` ([ADR-0049](../adr/0049-zone-traffic-mode.md)) | `ZoneTrafficModeDeclared` (only when the mode changes) |
| `DeclareAisleAccessProfile` | `PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile` (no Idempotency-Key: declaring the current profile is a no-op) | zone id, aisle code, optional `accessClass` and `levelAccess` (the WHOLE profile; `{}` clears it) | aisle exists (`aisle-not-found`); not decommissioned (`already-decommissioned`, checked first); every class one of `FLOOR`, `STEP`, `LIFT_LOW`, `LIFT_HIGH`, `VNA` (`unknown-access-class`); level keys `[A-Z0-9]+` and at most 64 levels (`invalid-level-access`). The current profile saves and publishes nothing; the profile has its own write path, so a geometry update can never revert it ([ADR-0054](../adr/0054-aisle-access-profile.md)) | `AisleAccessProfileDeclared` (only when the profile changes; a clear is announced with neither field) |
| `ListSiteRoleTransferDefaults` | `GET /site-roles/transfer-defaults` | none | read-only: the domain's role -> default transfer capability table (ADR-0037) | none |

### `SiteCapabilityChanged`: raised by `ChangeSiteTransferCapability`

`com.warehouse.wms.facility-layout.site.SiteCapabilityChanged` is a full
last-write-wins snapshot of a site's transfer capability
([ADR-0035](../adr/0035-site-transfer-capability-command.md)). Its wire
`data` fields are `site_code`, `transfer_origin_enabled`,
`transfer_destination_enabled` and `capability_revision`. They stay
snake_case, while every other event payload is camelCase: recasing them would
be a breaking `.v2` for network-inventory-planning (ADR-0035, decision D2).
The site aggregate owns the revision: the first change publishes revision 1
and every later real change adds exactly one. The `sites.version` guard makes
two concurrent changes of one site serialise, so two published snapshots
never share a revision. Consumers keep the highest `capability_revision`.
A periodic heartbeat ([ADR-0041](../adr/0041-site-capability-heartbeat.md),
use case `PublishSiteCapabilityHeartbeats`, every
`SITE_CAPABILITY_HEARTBEAT_INTERVAL`, default 5m) re-publishes the current
values of every active site with a declared capability with a fresh `time`
and `capability_revision` + 1, so a consumer's freshness window holds while
nothing changes; a `PUT` of the value a site already holds is still a no-op.
The event is keyed and subjected by the site code and travels through the
outbox like every other event; the analytics projector ignores it.

## Scheduled (timer, not a route)

| Use case | Trigger | Inputs | Invariants checked | Event raised |
|---|---|---|---|---|
| `PublishSiteCapabilityHeartbeats` | the `heartbeat.Loop` in `cmd/facility` ([ADR-0041](../adr/0041-site-capability-heartbeat.md)): one pass at boot, then a wake-up every `SITE_CAPABILITY_HEARTBEAT_INTERVAL` / 5 (interval default 5m, `0` disables it) | none; reads the active sites with a declared capability whose last heartbeat is at least one interval old (at most 500 per pass) | the site is still due and qualifying when loaded; site version check (`concurrent-modification`, a loser is counted as skipped, not an error); a failure on one site does not stop the others | `SiteCapabilityChanged` with the current values, a fresh `time` and `capability_revision` + 1, one per due site, through the outbox in the same transaction as the site row |

## Queries (read use cases)

| Use case | REST trigger | MCP tool | Inputs | Not-found → |
|---|---|---|---|---|
| `ListSites` | `GET /sites` | `list_sites` (each entry also carries `siteRole` (ADR-0037), `transferOriginEnabled`, `transferDestinationEnabled`, `capabilityRevision`) | none | n/a |
| `GetSite` | `GET /sites/{siteCode}`, `GET /sites/{siteCode}/transfer-capability` | n/a | site code | `site-not-found` |
| `GetSiteLayout` | `GET /sites/{siteCode}/layout` (`format=json` or `svg`, otherwise `invalid-layout-format`) | `get_site_layout` (the `site_layout` A2A skill too) | site code | `site-not-found`. Each aisle carries its optional `accessClass` and `levelAccess` ([ADR-0054](../adr/0054-aisle-access-profile.md)), omitted when it declares none |
| `ListLocationsByRole` | `GET /sites/{siteCode}/locations?role=` | `list_functional_locations` | site code, role | `site-not-found` |
| `ListZones` | `GET /sites/{siteCode}/zones` | n/a | site code | `site-not-found` |
| `ListFixedStructures` | `GET /sites/{siteCode}/structures` | n/a | site code | `site-not-found` |
| `GetZone` | `GET /zones/{zoneId}` | n/a | zone id | `zone-not-found` |
| `GetZoneGrid` | `GET /zones/{zoneId}/grid` | `get_zone_grid` | zone id | `zone-not-found`. Each column carries its aisle's optional `accessClass` and `levelAccess` ([ADR-0054](../adr/0054-aisle-access-profile.md)), omitted when the aisle declares none |
| `ListAisles` / `GetAisle` | `GET /zones/{zoneId}/aisles`, `GET /zones/{zoneId}/aisles/{aisleCode}` | n/a | zone id (+ aisle code) | `zone-not-found` / `aisle-not-found` |
| `ListCrossAisles` | `GET /zones/{zoneId}/cross-aisles` | n/a | zone id | `zone-not-found` |
| `GetZoneTravelGraph` | `GET /zones/{zoneId}/travel-graph` | `get_zone_travel_graph` | zone id | `zone-not-found`. Carries the zone's `trafficMode` when it is not `PEDESTRIAN` ([ADR-0049](../adr/0049-zone-traffic-mode.md)), like every zone read |
| `EstimateTravelDistance` | `GET /distance?from=&to=` | `estimate_travel_distance` | two location codes | `location-slot-not-found`. Two locations in different zones return 422 `no-route-between-zones`, and an unreachable waypoint returns 422 `no-route`. |
| `ListLocationTypes` / `GetLocationType` | `GET /location-types`, `GET /location-types/{name}` | n/a | name | `location-type-not-found` |
| `ListPlacementRules` / `GetPlacementRule` | `GET /placement-rules`, `GET /placement-rules/{ruleId}` | n/a | rule id | `placement-rule-not-found` |
| `GetLocationSlot` | `GET /locations/{locationCode}` | n/a | location code | `location-slot-not-found` |
| `GetLocationClassification` | `GET /locations/{locationCode}/classification` (ADR-0008) | n/a | location code | `location-slot-not-found`. Also reports the resolved `accessClass` of the slot's level (`levelAccess[level] ?? accessClass`, [ADR-0054](../adr/0054-aisle-access-profile.md)), omitted when its aisle declares none for it |

The MCP binary also registers `get_facility_catalog_growth_report` when
`REPORTS_BASE_URL` is set. That tool is not an application use case: it
calls the `facility-reports` REST API (`GET /reports/catalog-growth`). The
MCP server wires **only** read use cases, so it cannot mutate the map.

## Analytics projection (adapter, not a use case)

`facility-projector` applies eight of the events above
(`SiteRegistered`, `ZoneRegistered`, `AisleRegistered`,
`LocationTypeRegistered`, `PlacementRuleDefined`, `LocationSlotRegistered`,
`LocationSlotDecommissioned`, `FacilityLayoutImported`) to
`catalog_growth_rollup`. It works directly from the inbound Kafka adapter
through the `report.ProjectionStore` port
(`internal/adapters/inbound/kafka/analytics_consumer.go`), idempotently per
CloudEvents id. See the [Runbook](../operations/runbook.md#analytics-consumer-and-dlq-adr-0020-adr-0030).
