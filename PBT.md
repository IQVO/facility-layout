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
| `TestZoneTrafficModeAndPitchProp` | `internal/domain/zone` | TestZoneTrafficModeAndPitchProp: over any sequence of declarations, a new zone is PEDESTRIAN; a declaration returns the mode the zone had and sets the new one, a repeat is a no-op, an unknown mode or a decommissioned zone is refus |
| `TestLocationCodeRoundTripProp` | `internal/domain/shared` | TestLocationCodeRoundTripProp: seven valid segments build a code whose accessors return them, whose string form is the hyphen-joined segments, and which parses back to an equal code. |
| `TestParseLocationCodeAcceptsExactlyTheGrammarProp` | `internal/domain/shared` | TestParseLocationCodeAcceptsExactlyTheGrammarProp: for any text (random, or a valid code with one character swapped for a hostile one) the parser accepts exactly the grammar, and an accepted text is returned unchanged by String(). |
| `TestGLNCheckDigitProp` | `internal/domain/shared` | TestGLNCheckDigitProp: a 12-digit body plus its GS1 check digit is a valid GLN returned unchanged; every other final digit is refused; replacing any single digit of the body (keeping the check digit) is refused, because the mod-10 |
| `TestClosedVocabularyParsersProp` | `internal/domain/shared` | TestClosedVocabularyParsersProp: for any text each parser accepts exactly its documented values, returns them unchanged (Parse(String(x)) == x, no case folding or trimming), and refuses everything else with a non-nil error and the |
| `TestCapacityDimensionsPointValidityProp` | `internal/domain/shared` | TestCapacityDimensionsPointValidityProp: constructors accept exactly the documented ranges (capacity and dimensions strictly positive, z not negative), return what they were given, and an accepted value is never the zero value (th |
| `TestSegmentDistanceProp` | `internal/domain/shared` | TestSegmentDistanceProp: for a real segment, LengthM is the distance between the endpoints and is the same in both directions; DistanceToPoint is never negative, is no larger than the distance to either endpoint or to any point of |
| `TestLocationSlotModelProp` | `internal/domain/slot` | TestLocationSlotModelProp: any sequence of the slot's operations is checked against the documented rules: the exact refusal for each bad input in the documented check order, nothing changes when an operation is refused, a Decommis |
| `TestDistanceIsTheShortestRouteProp` | `internal/domain/travel` | TestDistanceIsTheShortestRouteProp: for every pair of waypoints Distance agrees with an independent all-pairs shortest-path computation (ErrNoRoute exactly when unreachable); a route starts at `from`, ends at `to`, walks only exis |
| `TestDistanceMetricProp` | `internal/domain/travel` | TestDistanceMetricProp: on a zone whose aisles are all two-way, every distance is symmetric, zero only from a waypoint to itself (a one-node route), and obeys the triangle inequality; an unknown waypoint is refused. |
| `TestOneWayAisleOnlyGoesForwardProp` | `internal/domain/travel` | TestOneWayAisleOnlyGoesForwardProp: on a single one-way aisle, walking forward along the bay order is reachable and walking back is not; the forward length is the centreline (or pitch times the gaps). |
| `TestRuleSetCheckProp` | `internal/domain/placement` | TestRuleSetCheckProp: Check agrees with the documented semantics for any rule set; refusals name the sentinel; the verdict does not depend on rule order; adding a Deny for the type that matches the zone always refuses it; adding a |

## Not covered, and why

- MCP tools and A2A skills take typed arguments decoded by the SDK; the only hand-written decoder is `a2a.decodeStrict` (fuzzed). The MCP site-layout resource URI check is a closure inside `registerResources`, not a target yet.
- `Site`, `Aisle`, `FixedStructure` and the cross-aisle aggregates have example tests only; the slot model test is the one state-machine test of this pass (`Zone` has a smaller sequence property).
- REST handlers beyond the shared decoders and the reports query, the OLTP outbox publisher and the use cases: example and httptest coverage only.
- Projector replay and database-backed behaviour: integration tests (testcontainers) cover them; Docker was not available for this run, so those were not run locally (CI runs them).

## Findings

- `a2a.decodeStrict` accepted a stray closing bracket after the document (`{}}`): `dec.More()` is false before `}`/`]`. Fixed by the kit (second token must be EOF); regression seeds are in `FuzzDecodeStrictAcceptsOnlyOneJSONValue`. Pure bug fix, no contract change.

## Observations (behaviour kept; not changed by this PR)

- **Analytics consumer: a payload that is not the JSON object the projection reads is retried.** A well-formed CloudEvent of a projected type whose `data` is a string, an array, or has a field of the wrong JSON type (`{"rowsSubmitted":"ten"}`) makes `HandleMessage` return `analytics: decode data: ...`, which is not `ErrNotCloudEvent`, so `handleWithRetry` retries it (`maxHandlerAttempts`, backoff 100ms..2s) before dead-lettering it. The end state (DLQ) is the same as for poison, but the partition waits out the retry window. `FuzzAnalyticsConsumer*` allow exactly `nil`, `ErrNotCloudEvent` and that one `analytics: decode data:` prefix, and assert that the failing payloads are exactly the ones that do not unmarshal into the documented wire shape. Classifying it as poison is a decision for the owner.
- **REST `decodeJSON` reads the first JSON document and ignores what follows it** (`{} {}` and `{}}` are accepted), pinned by `decode_test.go` ("data after the first document is unread"). The fuzz oracle pins that (an accepted body begins with a complete JSON value); it does not tighten it. The A2A `decodeStrict` is strict and had the `dec.More()` bug fixed (see Findings).
- **`NewCapacity`, `NewDimensions` and `NewPoint3D` accept NaN** (`NaN <= 0` and `NaN < 0` are false). Not reachable from JSON (no NaN literal), so the properties draw finite values only.
- Mutation checks (31 mutants over the code under test: parsers, GLN check digit, geometry, placement rules, the travel graph, the slot and zone aggregates, the analytics consumer and the two HTTP handlers) were all killed at 1000 rapid checks / the seed corpus. The only non-kill was widening a closed vocabulary with a value the generator cannot guess (`"BOX"`), which is not a meaningful mutant; narrowing it is killed.
