---
id: 0050-agent-authority-levels
title: "50. Agent authority levels on every MCP tool and A2A skill (AS-1)"
sidebar_label: 50. Agent authority levels (AS-1)
sidebar_position: 50
description: "ADR 0050 — Every MCP tool declares its Agentic Standard v2 authority level in tools/list _meta under com.warehouse/authority, and every A2A skill carries an authority:L<n> tag. facility-layout is read-only, so all seven tools and both skills are L1. Pinned by fitness tests and a fourth column in the MCP tool registry golden."
---

# 50. Agent authority levels on every MCP tool and A2A skill (AS-1)

## Status

**Accepted** (2026-12-06). Adopts rule AS-1 of the fleet Agentic Standard v2
(warehouse-docs `docs/architecture/agentic-standard.md` and
`agentic-coordination.md`) for the MCP surface of
[ADR 0007](./0007-mcp-inbound-adapter.md) and the A2A surface of
[ADR 0043](./0043-a2a-inbound-adapter.md). No route, tool, skill, schema or
behaviour changes. The reference implementation is IQVO/product-master
(its ADR 0014).

## Context

The fleet capability graph (warehouse-docs
`docs/architecture/agent-capability-graph.json`) classifies every agent
route by authority level, so an orchestrator or a reviewer can tell a fact
from a proposal from a state change without reading each handler. Every
facility-layout route showed up as `unclassified` because none of them
declared a level:

- MCP: `estimate_travel_distance`, `get_site_layout`, `get_zone_grid`,
  `get_zone_travel_graph`, `list_functional_locations`, `list_sites` (plus
  `get_facility_catalog_growth_report`, registered only when a reports
  client is configured, ADR 0010);
- A2A: `site_layout`, `travel_distance`.

The standard defines four levels: **L1** reads facts and changes nothing;
**L2** is a read-only recommendation or proposal (it raises no event);
**L3** changes state and carries an idempotency key; **L4** is an autonomous
write with no human gate, which no ADR grants anywhere in the fleet.

## Decision

1. Every MCP tool declares exactly one level in its `tools/list` `_meta`
   under the key `com.warehouse/authority` (`internal/adapters/inbound/mcp/authority.go`).
   This includes the conditional tool.
2. Every A2A skill on the Agent Card carries exactly one `authority:L<n>`
   tag, next to its existing `read` tag.
3. The levels for this context:

   | Surface | Name | Level | Reason |
   | --- | --- | --- | --- |
   | MCP | `list_sites` | L1 | reads the registered sites |
   | MCP | `get_site_layout` | L1 | reads one site's structure |
   | MCP | `get_zone_grid` | L1 | reads one zone's grid |
   | MCP | `list_functional_locations` | L1 | reads a site's locations by role |
   | MCP | `get_zone_travel_graph` | L1 | reads one zone's travel graph |
   | MCP | `estimate_travel_distance` | L1 | computes a fact of the map (a distance, flagged `estimated` when approximate); it proposes no action |
   | MCP | `get_facility_catalog_growth_report` | L1 | reads the analytical report via facility-reports |
   | A2A | `site_layout` | L1 | same read as `get_site_layout` |
   | A2A | `travel_distance` | L1 | same read as `estimate_travel_distance` |

   There is no L2, L3 or L4 route, so no L2/L3 reasoning applies.
   facility-layout is a read-only Open Host Service: its map is changed only
   through REST. Every tool already declared `ReadOnlyHint: true`, so no hint
   changed. If a write tool or skill is ever added, it is L3, carries an
   idempotency key, and needs its own ADR.
4. The level is a **declaration**, not access control. The surfaces stay
   unauthenticated ([ADR 0015](./0015-remove-rest-mcp-auth.md)).
5. Fitness sensors keep the declarations honest:
   - `mcp/authority_fitness_test.go` lists every tool over the real server,
     with a reports client so the conditional tool is included. It asserts
     exactly one valid level per tool: a tool with `ReadOnlyHint: false`
     must be L3, a read-only tool must be L1 or L2, and every tool must
     match the table above.
   - `a2a/authority_test.go` applies the same rule to the card's skills,
     where a skill tagged `write` must be L3.
   - Each sensor has a table showing it can fail.
   - `testdata/tool_registry.golden` gains a fourth TSV column `authority`
     (name, readOnly, destructive, authority). A dropped declaration is
     written as `-` and breaks the golden.

## Consequences

- The capability graph can classify all of this context's routes once the
  catalogue is refreshed from this repo.
- Adding a tool or skill without a level, or with the wrong level, fails
  `make check`. The fitness tables and the golden are the review point for
  any change of level.
- `authority.go` declares only the L1 constant and a parameterless
  `readAuthorityMeta()` helper. The repo's `unused` and `unparam` linters
  reject a dead L3 constant and a level argument that is always L1. A
  future write tool adds its own constant and helper.
- Out of scope: product-master's ADR 0014 also introduced a stateless
  Streamable HTTP handler, an extra resource and a prompt. This ADR adopts
  only AS-1.
