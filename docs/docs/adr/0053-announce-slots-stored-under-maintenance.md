---
id: 0053-announce-slots-stored-under-maintenance
title: "53. Slots stored under maintenance before periods existed are announced once, at boot"
sidebar_label: 53. Announce legacy out-of-service slots
sidebar_position: 53
description: "ADR 0053 — A one-shot, idempotent boot backfill gives every slot stored UnderMaintenance with no out-of-service period the period it was missing (reason OTHER, since the announcement, no expected return) and publishes LocationSlotTakenOutOfService through the transactional outbox in the same unit of work. Safe to run twice and on every replica; no new event; one partial index (migration 0017) keeps the boot query indexed."
---

# 53. Slots stored under maintenance before periods existed are announced once, at boot

## Status

**Accepted** (2026-12-17). Completes [ADR 0052](./0052-location-out-of-service.md)
(decision 3) without changing its contract. Reuses the transactional outbox of
ADR 0018, the version guard of ADR 0025 and the boot-worker shape of the
capability heartbeat ([ADR 0041](./0041-site-capability-heartbeat.md)).

## Context

ADR 0052 added out-of-service periods and the events
`LocationSlotTakenOutOfService` / `LocationSlotReturnedToService`. A row stored
with status `UnderMaintenance` before that (loaded by an external
facility-management system, or written before migration `0016`) has no period
columns and never published a taken fact. It reads as out of service (reason
`OTHER`, start unknown), but `LocationSlotRegistered` carries no status, so a
consumer that learns service state only from the events sees the slot as in
service until its return. inventory-storage is such a consumer (its ADR 0060):
its facility cache keeps putting new stock into those bins.

The facts the consumer acts on: it ignores a taken fact for a code it does not
know, orders a slot's facts by `since` (taken) and `returnedAt` (returned),
since the events carry no version, and dedupes by CloudEvents `id`.

## Decision

1. **A one-shot boot backfill in `facility`.** At every start, next to the
   capability heartbeat, `cmd/facility` runs the use case
   `AnnounceLegacyOutOfServiceSlots` once. It lists (paged by code, 500 per
   page) every slot with status `UnderMaintenance` and no recorded period. For
   each one it loads the aggregate, records the period it was missing, and in
   **one unit of work** saves the slot and writes `LocationSlotTakenOutOfService`
   to the outbox. The relay publishes it like any other fact.
2. **The period recorded.** Reason `OTHER` (the reason ADR 0052 already reads
   for such a row), `since` = the announcement instant, no `expectedBackAt`.
   The schema keeps no per-row change time (`location_slots` has no
   `updated_at` or status-change column) and golang-migrate records no time
   per migration, so the announcement is the earliest instant this service can
   vouch for. The event's `since` equals the stored `since` and its
   `occurredAt`, as for every other taken fact.
3. **Idempotent.** A slot with a recorded period is no longer a candidate, so a
   second run (the next boot, another replica) writes nothing. The domain
   method `RecordLegacyOutOfServicePeriod` refuses an `Active` or
   `Decommissioned` slot and one whose period is already recorded.
4. **Safe against concurrent writers.** The save is version-guarded (ADR 0025).
   A slot returned, retired or otherwise changed between the pass's read and
   its write answers `concurrent-modification`; that slot's unit of work rolls
   back with its outbox row. Replicas booting together race the same way, and
   exactly one announcement per slot survives. After a conflict the pass
   reloads the slot: one that no longer qualifies (the winner announced it, or
   it was returned or retired) counts as `NoLongerQualifies`, like a slot found
   in that state on the first read; one that still qualifies counts as
   `Conflicted`.
5. **Retry, then stop.** The runner (`internal/adapters/inbound/backfill`)
   repeats a pass that left work behind (a failure, or a `Conflicted` slot),
   30 s apart and at most 10 passes, then stops; what is still left is retried
   at the next start. Slots that no longer qualify are not work left behind,
   so the normal first boot of several replicas logs one INFO line and no
   WARN. A listed row whose stored code no longer parses is counted as
   `Unreadable` and skipped, and the cursor moves past it, so one bad row
   cannot block the backfill; it is reported (a WARN with the count and the
   first code), not retried. It never fails the service: it logs and lets
   `facility` keep serving.
6. **Rejected alternatives.**
   - A SQL migration that fills the period. It can record the period, but it
     cannot write the outbox row: the CloudEvents envelope is built in Go
     (ADR 0024), and copying it into SQL would be a second encoder. A
     migration that only fills the period would also remove the very marker
     (no period) the announcement needs.
   - An operator endpoint or command. It needs someone to remember to call it
     in every environment; the backlog is closed and small, and the boot step
     costs one indexed query per start once it is empty (decision 7).
   - Adding a status to `LocationSlotRegistered`, or a republish of every
     slot. Both change or flood a published contract to fix a few rows.
7. **One indexed query per start.** Migration `0017` adds the partial index
   `idx_location_slots_legacy_out_of_service ON location_slots (code) WHERE
   status = 'UnderMaintenance' AND out_of_service_reason IS NULL`. It holds
   only the candidates (none once the backfill is done), so the candidate
   query reads the index instead of scanning `location_slots` at every start;
   an integration test EXPLAINs the repository's exact query over 5000
   in-service slots and asserts the index and no sequential scan. The query
   spells the predicate as literals so the planner can match the partial
   index whatever the bind values.

No event or field changes: the AsyncAPI and the OpenAPI stay as they are. The
only schema change is the index of decision 7.

## Consequences

- Every slot stored `UnderMaintenance` reaches inventory-storage's cache as out
  of service after the first boot of a release carrying this change. A later
  return publishes `LocationSlotReturnedToService` with `outOfServiceSince`
  equal to the recorded start, later than it, so the consumer's ordering holds.
- A slot inventory-storage does not know yet (no `LocationSlotRegistered`
  consumed) ignores the taken fact, as for any other taken fact. That is the
  consumer's rule, not changed here.
- The recorded `since` is when facility-layout announced the slot, not when it
  physically went out of service. Readers that show "out since" for such a
  slot show the announcement time.
- The log lines `legacy out-of-service slots announced` (info),
  `... pass left slots behind; retrying` (warn) and `... left slots behind; the
  next start retries` (error) are the operator's view; see the runbook.
