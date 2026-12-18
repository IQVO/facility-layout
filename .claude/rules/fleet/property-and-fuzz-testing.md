---
paths:
  - "**/*_test.go"
  - "**/*.prop.test.ts"
  - "**/*.prop.test.tsx"
  - "Makefile"
---

# Fleet rule: property-based and fuzz tests

Every application carries both kinds of test. Example-based tests pin the cases someone thought of; these two pin the ones nobody did.

- **Libraries (one per language, no alternatives):** Go: native `testing.F` fuzzing + `pgregory.net/rapid` for properties. TypeScript: `fast-check` with `@fast-check/vitest`. Python: `hypothesis`. REST contract fuzzing stays with Schemathesis (the `contract` CI job); these tests cover what Schemathesis cannot reach: the domain, projectors, Kafka/CloudEvents decoding, MCP/A2A argument decoding.
- **Names and places:** `*_fuzz_test.go` holds `Fuzz*` targets, `*_prop_test.go` holds rapid tests whose names contain `Prop` (`make prop` selects by `-run Prop`, and only in the packages that import rapid: the `-rapid.checks` flag exists only in those test binaries). Same package and same build tags as the unit tests next to them (no testcontainers, no Docker), so `make test` and `make coverage` already run them.
- **Fuzz targets:** every decoder of untrusted bytes: request DTOs and query/cursor parsing, the CloudEvents envelope and `data` in the inbound Kafka consumers, MCP tool arguments and A2A message mapping, value-object parsers. The contract is "never panics, returns a typed error". Commit a seed corpus under `testdata/fuzz/<Target>/`. A crashing input the fuzzer finds is committed there too, in the PR that fixes the bug.
- **Properties:** a rapid state machine (`rapid.T.Repeat`) for the richest aggregates (legal transitions only, quantities never negative, terminal states stay terminal); idempotency (the same command or CloudEvent id twice equals once); projector replay (duplicates are no-ops, same read model); round trips (domain event -> CloudEvent -> decode); pagination (pages concatenate to the full list, no duplicates, no gaps); and the context's own domain math.
- **Write model-based tests as a harness struct with one small method per action** (`t.Repeat(map[string]func(*rapid.T){"reserve": h.reserve, ..., "": h.check})`), not as closures inside one function: golangci-lint's gocognit (limit 20) fails the closure form. Compare errors with `errors.Is` (errorlint). Name a helper type or function after what it models, because test files share the package's namespace (a `row` or `mustQty` may already exist).
- **A property must be able to fail.** Before opening the PR, break the code under test by hand (invert a guard) and confirm the property fails and shrinks to a small case, then revert. A property that restates the implementation is not a property.
- **Never loosen a property to make it pass.** A failing property is a finding: report it, fix the code in its own commit, commit rapid's/fuzz's minimal failing input as the regression test.
- **Gates:** `make prop` (1000 checks) and `make fuzz-smoke` (10s per target) run in the CI job `prop-fuzz` on every PR; the nightly workflow `fuzz-nightly.yml` runs each target 5 minutes and opens the `harness:red` issue on a crash (never blocks a PR). `repo_lint --require-pbt` (R14) fails a service with no `Fuzz*` or no rapid test.
- Context boundaries still hold: process-path-management and labor-performance tests use local fakes only, never a sibling's REST or MCP. CloudEvents 1.0 stays mandatory, so event fuzz and round-trip tests go through the repo's own envelope helper, never a flat shape.
- Document what is covered and what is not in the repo's `PBT.md` (start from `PBT.md` in the template).
