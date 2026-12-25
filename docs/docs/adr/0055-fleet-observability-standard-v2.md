---
id: 0055-fleet-observability-standard-v2
title: "55. Fleet observability standard v2"
sidebar_label: 55. Observability standard v2
sidebar_position: 55
description: "ADR 0055 — one HTTP observability chain for all servers (probes excluded), traced analytics pools and reports client, a producer span per published message and a consumer span in the projector, one bounded span per MCP tool call and A2A skill, and failure descriptions that never quote a message."
---

# 55. Fleet observability standard v2

## Status

**Accepted** (2026-12-25). Extends [ADR 0012](./0012-observability-opentelemetry.md).

## Context

Telemetry was set up in every binary, but the MCP and A2A servers had no
server spans, `/readyz` was traced, the projector consumed without spans,
published messages had no producer span, the analytics pools were untraced,
and decode errors could quote the message payload into logs and the
`x-dlq-error` header.

## Decision

- Every HTTP server installs `internal/adapters/httpobs`: request id, otelchi
  span, duration and active-request metrics, request log, panic recovery.
  `/healthz` and `/readyz` are excluded.
- Every pgxpool uses the otelpgx tracer and exports pool statistics.
- The `facility-reports` client of the MCP server uses `otelhttp`.
- Every published message, dead letters included, has a `kafka.publish`
  producer span; a relayed outbox row parents it to the stored context
  ([ADR 0038](./0038-outbox-trace-context.md)). The projector opens a
  `kafka.consume` span per message.
- One span per MCP tool call (refused calls included) and per A2A skill. Names
  come from a fixed set; the status holds an error slug or problem title.
- A failed message is described by class (field, type, offset, SQLSTATE), never
  by error text, in logs, spans and `x-dlq-error`.

## Consequences

- `x-dlq-error` is less detailed. The dead-lettered message itself is kept
  byte for byte, so it can be decoded again to find the cause.
- A relayed message now carries the producer span in `traceparent`, not the
  request span that wrote the row; both are in the same trace. A row with no
  stored context starts a new trace.
