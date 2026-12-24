---
id: 0054-aisle-access-profile
title: "54. An aisle declares how its levels are reached: an access profile"
sidebar_label: 54. Aisle access profile
sidebar_position: 54
description: "ADR 0054 — Aisle gains an optional access profile: a default access class (FLOOR, STEP, LIFT_LOW, LIFT_HIGH or VNA) and a per-level map keyed by the exact level segment text. Declared after registration with PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile, full-state replacement, an empty profile clears it, announced by the new AisleAccessProfileDeclared event; AisleRegistered and every other event unchanged. FLOOR derives no requirement. Nothing is enforced in this context."
---

# 54. An aisle declares how its levels are reached: an access profile

## Status

**Accepted** (2026-12-22). Additive in the style of
[ADR 0049](./0049-zone-traffic-mode.md) (a fact declared after
registration, announced by its own event) and
[ADR 0040](./0040-slot-handling-unit.md) (an optional attribute whose
absence is today's behaviour): no existing route, event, field or column
changes meaning. Reuses the CloudEvents envelope of
[ADR 0024](./0024-cloudevents-mandatory-envelope.md) and the Published
Language rules of [ADR 0013](./0013-first-published-language-consumer.md).

## Context

A bin on the floor is reached by walking; a bin on the second rack level
needs a step; one at six metres needs a lifting truck; a very narrow aisle
needs a truck built for it. The building is the only place that knows which
is which, and `facility-layout` is its system of record — but it says
nothing today about how a location is *reached*. A consumer that wants to
tell a task a walker can do from one that needs a lifting truck has no
published fact to read.

What the model offers to hang such a fact on:

- `Zone`, `Aisle` and `LocationSlot` are aggregates; `Bay` and `Level` are
  not. A level is only the sixth segment of a location code, so there is no
  record of it to carry a field or to publish.
- A location code resolves to its aisle and its level by string rule alone
  (`AisleID()` is the first four segments, `Level()` the sixth).
- The level segment is `[A-Z0-9]+` text, sorted as a string everywhere it is
  sorted; no numeric parse of it exists. `levelPitchM` is a zone attribute,
  and a slot's height is not stored (geometry `zM` is optional).
- The one aisle event raised after registration is `AisleGeometryUpdated`, a
  geometry fact, and `AisleRegistered` is raised once, before anyone can
  have declared anything about the aisle.

Racking is uniform along an aisle and changes from one level to the next:
the physical world is an aisle plus a level.

## Decision

1. **Model.** An `Aisle` gains an optional `AccessProfile`: a default
   `accessClass` and a map `levelAccess` from level to class. Both empty
   means *no requirement recorded*, which is what every aisle means today.
   The profile belongs to the aisle because a level is not an aggregate; a
   level is a **key inside** the aisle's profile, never a record of its own.
2. **Vocabulary.** `shared.AccessClass` has five values: `FLOOR`, `STEP`,
   `LIFT_LOW`, `LIFT_HIGH`, `VNA`, parsed by exact match (anything else,
   including the empty string and a different case, is
   `shared.ErrUnknownAccessClass`). There is **no hierarchy**: `LIFT_HIGH`
   does not imply `LIFT_LOW`. A consumer that wants "a truck covers both"
   lists both classes on the truck and does a plain subset match.
3. **Level key.** A key is the **exact level segment text** of a location
   code (`"06"`, not `6`), matching `[A-Z0-9]+`, and there are **at most 64
   keys** per profile. A key is never parsed as a number, never padded and
   never trimmed: it is compared as the same string the location code
   carries. A key that breaks the pattern, or a 65th key, makes the whole
   profile invalid (`aisle.ErrInvalidLevelAccess`,
   `422 invalid-level-access`). A class outside the vocabulary, as the
   aisle default or as a level's value, is `shared.ErrUnknownAccessClass`
   (`422 unknown-access-class`). Both are functions of the request alone, so
   both are final answers.
4. **Resolution rule.** One rule, written here and implemented by
   consumers: `effective(code) = levelAccess[level(code)] ?? accessClass ??
   none`. A level entry beats the aisle default; no entry and no default
   means no requirement. `FLOOR` means **"everybody can reach it"**: **a
   consumer derives nothing from `FLOOR`**. It exists so an aisle whose
   default is `LIFT_LOW` can say level `01` is `FLOOR`.
5. **Command.** `DeclareAccessProfile` is a command with an event, a full-
   state replacement. A `Decommissioned` aisle refuses first
   (`aisle.ErrAisleDecommissioned`, `409 already-decommissioned`, as
   `SetCentreline` does); an invalid profile is refused and changes nothing;
   declaring the profile the aisle already has reports that nothing
   changed, writes nothing and publishes nothing, so the `PUT` is
   idempotent. An **empty profile clears** the requirement. Unlike
   [ADR 0040](./0040-slot-handling-unit.md) and
   [ADR 0049](./0049-zone-traffic-mode.md), which cannot clear, a
   requirement that could never be removed after a rack is reconfigured
   would strand every task that needs it.
6. **Event.** A change saves the aisle and publishes
   `com.warehouse.wms.facility-layout.aisle.AisleAccessProfileDeclared`
   (`dataschema`
   `urn:warehouse:facility-layout:events:AisleAccessProfileDeclared:v1`) in
   one unit of work through the outbox, keyed and `subject`-ed by `aisleId`
   so it lands on the aisle's partition after its `AisleRegistered`, on both
   the events and the analytics topics. `data` carries `aisleId`, `zoneId`,
   `siteCode`, `accessClass` (omitted when none), `levelAccess` (omitted
   when empty) and `declaredAt` (equal to `occurredAt`). A consumer
   **replaces its row for `aisleId`** with the declared state; neither field
   present means delete the row. Clearing is announced, never silent.
   `AisleRegistered` and every other event are unchanged, byte for byte.
7. **REST and reads.** `PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile`
   with `{"accessClass": "LIFT_LOW", "levelAccess": {"01": "FLOOR", "06":
   "LIFT_HIGH"}}` declares the profile and returns the aisle (`200`;
   `404 aisle-not-found`, `409 already-decommissioned`,
   `422 unknown-access-class`, `422 invalid-level-access`,
   `400 malformed-request-body`). It is naturally idempotent and takes no
   `Idempotency-Key`, like the handling-unit `PUT`
   ([ADR 0019](./0019-idempotency-key-middleware.md) covers creations
   only), and its body is read through the adapter's one body reader without
   closing the request schema (ADR 0049 decision 4). Every aisle read gains
   the two optional fields, omitted when none, so an aisle that never
   declared a profile reads exactly as before; the classification read of a
   location gains the **resolved** class (decision 4), omitted when none.
   The read-only agent surfaces that return an aisle carry the fields
   through their mapping; no tool and no skill is added.
8. **Storage.** Migration `0018`: nullable `aisles.access_class TEXT` with a
   `CHECK` on the five values and nullable `aisles.level_access JSONB` with a
   `CHECK` that it is an object. No default: every existing aisle reads *no
   requirement* the moment the migration applies.
9. **Nothing is enforced here.** This context publishes how a place is
   reached; it never refuses a task, a worker or a truck because of it.
   Whether a requirement is enforced is each consumer's per-site choice,
   off until a site opts in.
10. **The profile has its own write path.** The `aisles` table keeps no
    version column, and `Save` rewrites every aisle fact, so a profile
    written by `Save` could be reverted by any update that loaded the aisle
    before a declaration (a geometry change, for one), and a declaration
    could revert that update in turn. So the repository gives the profile a
    method of its own, `SaveAccessProfile`, whose `UPDATE` names only
    `access_class` and `level_access`, and the `UPDATE` arm of `Save` no
    longer writes them; a new aisle's `INSERT` still does, `NULL` for the
    empty profile. `SaveAccessProfile` on an aisle that is not stored is
    `ports.ErrNotFound` and creates nothing. Two declarations can still race,
    and the last writer wins: that is sound because a declaration is the
    whole profile, never a merge, and re-declaring a profile is idempotent.
    Both adapters pass one shared contract test for this.

**Non-goal.** None of this is a safety function. A class says how a bin is
usually reached, not that a given truck may be driven into a given aisle.

## Rejected alternatives

- **Slot level.** Exact, but it needs one event per slot, a per-slot copy of
  every slot in each consumer (tens of thousands of rows) and a fresh
  declaration for every slot registered later. Racking is uniform per aisle
  and level, so the aisle plus a level map says the same with a handful of
  rows. A slot-level override can be added later as an additive event (as
  the handling unit was), if a mixed aisle ever needs one.
- **Zone level.** Too coarse: one zone holds floor-pick aisles and high-bay
  aisles side by side, and a zone carries no level at all.
- **Deriving the class from height.** A level's height is not stored (`zM`
  is optional per slot) and `levelPitchM` is a zone attribute. Deriving a
  class would hard-code thresholds, a lifting truck's reach among them, in
  a context that has none and should not. The class is declared, not
  inferred.
- **Prohibited classes.** "A truck of this kind must not enter" is already
  expressed by a positive requirement: a `VNA` aisle requires the `VNA`
  class, so a truck without it is refused. A real prohibition needs a second
  set on every task and a disjointness test in each consumer's claim, which
  breaks "one plain subset match" and adds a field every task consumer must
  honour. Not built; revisit only for a case a positive requirement cannot
  express.
- **A field on `AisleRegistered`.** The profile is declared after the aisle
  exists, and `AisleRegistered` is raised once, before. A later change would
  need an event anyway, and two ways to say one fact would give a consumer
  two sources to reconcile. `AisleRegistered` stays unchanged, as
  `ZoneRegistered` did in ADR 0049.
- **A numeric level key or an ordinal.** The location code carries text and
  this context never parses it as a number; an ordinal would be a second
  vocabulary for the same segment.

## Consequences

- Every aisle that existed before this ADR reads *no requirement* the moment
  migration `0018` applies; no declaration is needed to keep today's
  behaviour.
- Consumers that ignore unknown event types are unaffected. A consumer that
  pins this context's AsyncAPI must refresh its pin (the fleet's
  pinned-contract gate compares bytes to live develop). Until a consumer
  ships, the new message is marked as having no wired consumer.
- A consumer keeping a per-aisle copy applies last-write-wins per `aisleId`
  and resolves any location code with one keyed lookup plus the sixth
  segment of the code.
- A site loaded by `POST /location-imports` needs one `PUT` per aisle: the
  import rows carry no access profile, as they carry no handling unit
  ([ADR 0040](./0040-slot-handling-unit.md)).
- Declaring or changing a profile moves nothing: tasks already created keep
  what they were created with, and nothing in this context reacts to the
  change.
- A profile changed and changed back publishes two events with two ids,
  ordered by the aisle's partition key.
