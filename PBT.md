# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzDecodeJSONReadsTheFirstValue` | `internal/adapters/inbound/http` | FuzzDecodeJSONReadsTheFirstValue: any request body either decodes or is refused with an RFC 7807 400; an accepted body begins with one complete JSON value (this adapter reads the first document and ignores what follows it: lenient |
| `FuzzContainsNULAgreesWithJSONStrings` | `internal/adapters/inbound/http` | FuzzContainsNULAgreesWithJSONStrings: containsNUL never panics on any bytes, and for a JSON string it agrees with the string itself (raw NUL byte or the \u0000 escape found; an escaped backslash followed by "u0000" is not a NUL). |
| `FuzzCatalogGrowthQuery` | `internal/adapters/inbound/http` | FuzzCatalogGrowthQuery: any raw query string on GET /reports/catalog-growth never panics the handler and is answered 200 or an RFC 7807 400 (never 500 with a healthy store); a 200 means `from` and `to` are RFC 3339 timestamps and  |
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzAnalyticsConsumerHandleEventData` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerHandleEventData: a well-formed CloudEvent around ANY data never panics the consumer; the outcome is nil or a classified poison error; a payload that matches the wire contract is projected exactly once and any  |
| `FuzzAnalyticsConsumerHandleRawMessage` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerHandleRawMessage: any bytes on the topic never panic the consumer; the outcome is nil or a classified poison error, and nothing is projected unless the bytes are a valid CloudEvent. |
| `FuzzParseLocationCode` | `internal/domain/shared` | FuzzParseLocationCode: never panics; an accepted text is exactly the grammar and rebuilds to itself. |
| `FuzzParseGLN` | `internal/domain/shared` | FuzzParseGLN: never panics; an accepted text is 13 ASCII digits whose last digit is the check digit of the first twelve, and it is returned unchanged. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestIdempotencyKeyShapeProp` | `internal/adapters/inbound/http` | TestIdempotencyKeyShapeProp: 1..128 printable ASCII characters are valid; an empty key, one longer than 128, or any key holding a control, DEL or non-ASCII character is not. |
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestZoneModelProp` (+ `...Coverage`) | `internal/domain/zone` | Model-based (replaces wave 1's `TestZoneTrafficModeAndPitchProp`): DeclareTrafficMode, SetPitch, AssignGLN, Decommission, legal and illegal, against an independent model; a refusal changes nothing; a zone stored before ADR-0049 (RehydrateZone alone, raw zero/negative pitches) reads PEDESTRIAN and the default pitches; Rehydrate of the stored zone equals the zone. |
| `TestNewZoneValidationProp` | `internal/domain/zone` | NewZone accepts exactly non-empty [A-Z0-9] codes (range ends included, ASCII neighbours refused) and a known temperature class, in the documented refusal order. |
| `TestSiteModelProp` (+ `...Coverage`) | `internal/domain/site` | Model-based: AssignGLN, ChangeTransferCapability, ChangeRole, Decommission, HeartbeatDue/HeartbeatTransferCapability and a clock, legal and illegal; revision rules (first snapshot always a change, identical one a no-op, heartbeat +1 only when due at `>= interval`), revision monotonic, retired site frozen, Rehydrate round trip. Explicit 5-80 step weighted loop (see Model-based coverage). |
| `TestNewSiteValidationProp` | `internal/domain/site` | NewSiteWithRole accepts exactly a non-empty [A-Z0-9] code, a name and a known role, in order; ParseRole is exact; Roles() is UNSPECIFIED then the ADR-0037 list. |
| `TestAisleModelProp` / `TestCrossAisleModelProp` (+ `...Coverage`) | `internal/domain/aisle` | Model-based: Aisle SetCentreline/Decommission and CrossAisle Decommission/Connects, legal and illegal, Rehydrate round trips. |
| `TestNewAisleValidationProp` / `TestNewCrossAisleValidationProp` | `internal/domain/aisle` | Constructor refusal order and postconditions (ASCII range ends, hint >= 0, direction, distinct ends). |
| `TestFixedStructureValidationProp` | `internal/domain/structure` | Constructor refusal order, exact ParseKind vocabulary, Rehydrate equality. |
| `TestOutOfServiceCopyProp` | `internal/domain/shared` | Copy is equal and shares no expected-back instant with the original. |
| `TestServiceModelProp` (+ `...Coverage`) | `internal/application/usecases` | Application model over the in-memory adapters: register / take out of service / return / decommission / declare handling unit, site capability and role, zone traffic mode; documented refusals publish nothing; each accepted command publishes exactly one event whose CloudEvents 1.0 wire form (real Kafka encoder + `cloudevents.Decode`) has the predicted type and subject; a replayed capability/role/traffic-mode PUT answers the same state and publishes no second event. |
| `TestLocationCodeRoundTripProp` | `internal/domain/shared` | TestLocationCodeRoundTripProp: seven valid segments build a code whose accessors return them, whose string form is the hyphen-joined segments, and which parses back to an equal code. |
| `TestParseLocationCodeAcceptsExactlyTheGrammarProp` | `internal/domain/shared` | TestParseLocationCodeAcceptsExactlyTheGrammarProp: for any text (random, or a valid code with one character swapped for a hostile one) the parser accepts exactly the grammar, and an accepted text is returned unchanged by String(). |
| `TestGLNCheckDigitProp` | `internal/domain/shared` | TestGLNCheckDigitProp: a 12-digit body plus its GS1 check digit is a valid GLN returned unchanged; every other final digit is refused; replacing any single digit of the body (keeping the check digit) is refused, because the mod-10 |
| `TestClosedVocabularyParsersProp` | `internal/domain/shared` | TestClosedVocabularyParsersProp: for any text each parser accepts exactly its documented values, returns them unchanged (Parse(String(x)) == x, no case folding or trimming), and refuses everything else with a non-nil error and the |
| `TestCapacityDimensionsPointValidityProp` | `internal/domain/shared` | TestCapacityDimensionsPointValidityProp: constructors accept exactly the documented ranges (capacity and dimensions strictly positive, z not negative), return what they were given, and an accepted value is never the zero value (th |
| `TestSegmentDistanceProp` | `internal/domain/shared` | TestSegmentDistanceProp: for a real segment, LengthM is the distance between the endpoints and is the same in both directions; DistanceToPoint is never negative, is no larger than the distance to either endpoint or to any point of |
| `TestLocationSlotModelProp` (+ `...Coverage`) | `internal/domain/slot` | Model-based (wave 1 upgraded): every command incl. RecordLegacyOutOfServicePeriod, legal and illegal; a refusal changes nothing (before/after view); identity fields checked against literals, not read back; a slot stored UnderMaintenance without a period (legacy) gets exactly one; Rehydrate + WithPersisted* of the stored slot equals the slot. |
| `TestDistanceIsTheShortestRouteProp` | `internal/domain/travel` | TestDistanceIsTheShortestRouteProp: for every pair of waypoints Distance agrees with an independent all-pairs shortest-path computation (ErrNoRoute exactly when unreachable); a route starts at `from`, ends at `to`, walks only exis |
| `TestDistanceMetricProp` | `internal/domain/travel` | TestDistanceMetricProp: on a zone whose aisles are all two-way, every distance is symmetric, zero only from a waypoint to itself (a one-node route), and obeys the triangle inequality; an unknown waypoint is refused. |
| `TestOneWayAisleOnlyGoesForwardProp` | `internal/domain/travel` | TestOneWayAisleOnlyGoesForwardProp: on a single one-way aisle, walking forward along the bay order is reachable and walking back is not; the forward length is the centreline (or pitch times the gaps). |
| `TestRuleSetCheckProp` | `internal/domain/placement` | TestRuleSetCheckProp: Check agrees with the documented semantics for any rule set; refusals name the sentinel; the verdict does not depend on rule order; adding a Deny for the type that matches the zone always refuses it; adding a |

## Model-based coverage

Wave 2 (fleet rule sections 1-2). Every package of `internal/domain` and the main use-case service, with its class:

| Package | Class | Test | Notes |
|---|---|---|---|
| `internal/domain/slot` | A (LocationSlot: Decommission, DeclareHandlingUnit, SetGeometry, SetPickSequence, TakeOutOfService, ReturnToService, RecordLegacyOutOfServicePeriod, AssignGLN, AssignSpotKind) | `TestLocationSlotModelProp` + `...Coverage` | Upgraded from wave 1: added the legacy-period command and start state, Rehydrate round trip, before/after view on every refusal, literal identity fields, generator coverage. `t.Repeat`. |
| `internal/domain/site` | A (Site: AssignGLN, ChangeTransferCapability, ChangeRole, Decommission, HeartbeatTransferCapability) | `TestSiteModelProp` + `...Coverage`, `TestNewSiteValidationProp` | Explicit 5-80 step loop with a weighted menu: with `t.Repeat`'s uniform menu the terminal Decommission ended most runs before a second heartbeat fell due, so the coverage test missed "heartbeat again" at 100 checks. Heartbeat intervals sit on the clock's 30-minute grid, plus an anchored draw of exactly the elapsed time. |
| `internal/domain/zone` | A (Zone: DeclareTrafficMode, SetPitch, AssignGLN, Decommission) | `TestZoneModelProp` + `...Coverage`, `TestNewZoneValidationProp` | Replaces wave 1's `TestZoneTrafficModeAndPitchProp` (no illegal-state view check, no GLN, no Rehydrate, no coverage). `t.Repeat`. |
| `internal/domain/aisle` | A (Aisle: SetCentreline, Decommission; CrossAisle: Decommission, Connects) | `TestAisleModelProp`, `TestCrossAisleModelProp` + `...Coverage`, two constructor properties | `t.Repeat`. |
| `internal/domain/structure` | B (immutable FixedStructure, no commands) | `TestFixedStructureValidationProp` | Constructor postconditions, ParseKind, Rehydrate. |
| `internal/domain/placement` | B (rules, types, predicates) | wave 1 `TestRuleSetCheckProp` | Already covered (100% mutation). |
| `internal/domain/travel` | B (shortest-path graph) | wave 1 `TestDistanceIsTheShortestRouteProp` (reference oracle), `TestDistanceMetricProp`, `TestOneWayAisleOnlyGoesForwardProp` | Already covered. |
| `internal/domain/shared` | B + D (value objects, parsers) | wave 1 properties + `FuzzParseLocationCode`/`FuzzParseGLN`; new `TestOutOfServiceCopyProp` | |
| `internal/application/usecases` | application service | `TestServiceModelProp` + `...Coverage` | Explicit 5-80 step weighted loop plus anchored slot codes (3 in 4 draws name a slot the model holds): uniformly, a slot was rarely taken out of service and returned in one run. |

Read models: the analytics projection (`internal/analytics`, `adapters/outbound/analyticsstore`) is class C; its replay/duplicate-id behaviour is pinned by the consumer fuzz targets above and the testcontainers integration tests (unchanged in this wave).

Every coverage test was run `-count=200` at rapid's default 100 checks (gremlins runs them without `-rapid.checks`) with no miss. Every new property was checked against a hand mutation (17 mutants, `go test -overlay` on a scratch copy, never the worktree): all killed and shrunk, e.g. a legacy period recorded twice, the first capability snapshot treated as a no-op, a heartbeat due on a retired site, ChangeRole answering the new role as previous, a raw (`""`) previous traffic mode, a dropped persisted traffic mode, a centreline accepted on a retired aisle, `Connects` answering itself, `OutOfService.Copy` aliasing, a replayed role PUT announced again, a decommission announced under the wrong subject, and the out-of-service reason checked after the slot lookup.

## Not covered, and why

- MCP tools and A2A skills take typed arguments decoded by the SDK; the only hand-written decoder is `a2a.decodeStrict` (fuzzed). The MCP site-layout resource URI check is a closure inside `registerResources`, not a target yet.
- The `Idempotency-Key` middleware (`RequireIdempotencyKey`) is one Postgres transaction with the key row and has no in-memory store, so key replay is covered by the http package's `idempotency_*_integration_test.go` (testcontainers), not by the application model; the model covers the PUT-style replays (capability, role, traffic mode).
- REST handlers beyond the shared decoders and the reports query, the OLTP outbox publisher and the use cases: example and httptest coverage only.
- Projector replay and database-backed behaviour: integration tests (testcontainers) cover them; Docker was not available for this run, so those were not run locally (CI runs them).

## Findings

- `a2a.decodeStrict` accepted a stray closing bracket after the document (`{}}`): `dec.More()` is false before `}`/`]`. Fixed by the kit (second token must be EOF); regression seeds are in `FuzzDecodeStrictAcceptsOnlyOneJSONValue`. Pure bug fix, no contract change.

## Observations (behaviour kept; not changed by this PR)

- **`PUT /locations/{code}/handling-unit` announces a repeat.** `DeclareLocationHandlingUnit` publishes `LocationSlotHandlingUnitDeclared` for every accepted declaration, also when the slot already holds that unit, while the other PUT-style commands (transfer capability, site role, zone traffic mode) are no-ops on a repeat. `TestServiceModelProp` pins the current behaviour (one event per accepted declaration). Making the repeat a no-op is a contract decision for the owner.
- **A retired zone still accepts `AssignGLN` and `SetPitch`.** Site, slot and aisle freeze their facts once decommissioned; `Zone` freezes only its traffic mode. Not reachable today (both are called only by `RegisterZone`, on a new zone); `TestZoneModelProp` pins the current behaviour.
- **`Aisle.SetCentreline` refuses the zero segment with an ad-hoc `errors.New`**, so a caller cannot `errors.Is` it. `SetAisleGeometry` only passes segments built by `NewSegment`, so it is not reachable from the API; the model asserts "an error that is not ErrAisleDecommissioned".

- **Analytics consumer: a payload that is not the JSON object the projection reads is retried.** A well-formed CloudEvent of a projected type whose `data` is a string, an array, or has a field of the wrong JSON type (`{"rowsSubmitted":"ten"}`) makes `HandleMessage` return `analytics: decode data: ...`, which is not `ErrNotCloudEvent`, so `handleWithRetry` retries it (`maxHandlerAttempts`, backoff 100ms..2s) before dead-lettering it. The end state (DLQ) is the same as for poison, but the partition waits out the retry window. `FuzzAnalyticsConsumer*` allow exactly `nil`, `ErrNotCloudEvent` and that one `analytics: decode data:` prefix, and assert that the failing payloads are exactly the ones that do not unmarshal into the documented wire shape. Classifying it as poison is a decision for the owner.
- **REST `decodeJSON` reads the first JSON document and ignores what follows it** (`{} {}` and `{}}` are accepted), pinned by `decode_test.go` ("data after the first document is unread"). The fuzz oracle pins that (an accepted body begins with a complete JSON value); it does not tighten it. The A2A `decodeStrict` is strict and had the `dec.More()` bug fixed (see Findings).
- **`NewCapacity`, `NewDimensions` and `NewPoint3D` accept NaN** (`NaN <= 0` and `NaN < 0` are false). Not reachable from JSON (no NaN literal), so the properties draw finite values only.
- Mutation checks (31 mutants over the code under test: parsers, GLN check digit, geometry, placement rules, the travel graph, the slot and zone aggregates, the analytics consumer and the two HTTP handlers) were all killed at 1000 rapid checks / the seed corpus. The only non-kill was widening a closed vocabulary with a value the generator cannot guess (`"BOX"`), which is not a meaningful mutant; narrowing it is killed.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
