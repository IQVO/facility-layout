---
id: 0051-analytics-consumer-waits-for-its-topic-before-joining
title: "51. The analytics consumer waits for its topic before joining its group"
sidebar_label: 51. Consumer waits for its topic
sidebar_position: 51
description: "ADR 0051 — kafka-go joins the consumer group inside NewReader; a topic missing at that moment gets an empty assignment and is never picked up. The projector's analytics consumer now polls topic metadata until warehouse.facility.analytics exists, then builds its reader, with no upper bound, a clean cancel and no topic creation. /readyz is unchanged."
---

# 51. The analytics consumer waits for its topic before joining its group

## Status

**Accepted** (2026-12-13). Narrows nothing and changes no contract: the topic,
the group, the CloudEvents envelope ([ADR 0024](./0024-cloudevents-mandatory-envelope.md)),
the DLQ ([ADR 0030](./0030-dlq-bounded-retry-and-slog-otel-bridge.md)) and the
environment contract are as they were. It refines decision 5 of
[ADR 0039](./0039-postgres-and-kafka-are-the-only-runtime.md) (readiness checks
the broker, not the topics), which stays true. No earlier ADR in this repository
recorded the limit below, so there is no status note on an older record.

## Context

`cmd/facility-projector` is the one Kafka group consumer in this repository: it
reads `warehouse.facility.analytics` (the `AnalyticsConsumer`). That topic is
created by the first write of `cmd/facility`'s outbox relay (fleet convention:
the producing writer creates it, this service never does). On a fresh cluster
the projector can therefore start before the topic exists.

Verified for this decision on kafka-go v0.4.51 and
`confluentinc/confluent-local:7.6.1` with `auto.create.topics.enable=false`:

- `kafkago.NewReader` starts the consumer group join at **construction**, not
  at the first fetch.
- kafka-go's group leader tolerates a missing topic and returns a generation
  with **empty assignments**.
- `WatchPartitionChanges` is off by default (and on this reader), so nothing
  triggers a rebalance when the topic later appears: the heartbeat keeps the
  empty generation alive and the consumer stays silent until the process
  restarts. The report never moves although the topic fills up.

The red-first test, `TestAnalyticsConsumerPicksUpTopicCreatedAfterStart`
(`internal/adapters/inbound/kafka/topic_wait_integration_test.go`), reproduces
it on unmodified `develop`: the consumer starts before its topic exists, the
topic is created and one valid `SiteRegistered` published 3 s later, and the
consumer never picks it up —
`the consumer picked the topic up after it appeared: not reached within 60s`.

Two near-misses hide the defect on other setups:

- On a broker with `auto.create.topics.enable=true` the consumer's own
  offset/metadata round trips create the topic, so the missing-topic window
  never exists.
- On a fresh cluster the FIRST group join fails for several seconds with
  `Group Coordinator Not Available` while the internal offsets topic
  bootstraps; a topic appearing inside that window beats the first successful
  join. The test therefore bootstraps the group coordinator with a throwaway
  group first.

## Decision

1. `AnalyticsConsumer.Run` waits before the group joins: a `topicWait` polls
   the broker metadata (`kafkago.Client.Metadata` with the explicit topic) until
   the topic exists with a leader.
2. The reader is built **after** the wait (`lazyReader`), once. The constructor
   no longer calls `kafkago.NewReader`. A `Reader` injected on the struct (unit
   tests) is used as-is. `Close` before `Run`, or during the wait, releases
   nothing and returns nil.
3. Wait semantics: capped exponential backoff (250 ms doubling to 5 s), **no
   upper bound**, one INFO log per ~10 s naming the missing topic, and a
   cancelled context ends the wait; `Run` then returns `nil` like every other
   clean stop of this consumer. A probe error (broker down at boot) is retried
   exactly like a missing topic.
4. Topics stay **out of `/readyz`**: the projector's readiness is still the drain
   gate, a Postgres ping and a Kafka broker check ([ADR 0039](./0039-postgres-and-kafka-are-the-only-runtime.md),
   decision 5). The wait lives in the consumer startup path only.
5. The probe never creates a topic. Each poll uses a FRESH `kafkago.Transport`
   (a shared transport serves metadata from its cached cluster layout and keeps
   answering "does not exist" after the topic appeared); the transport's cache
   is populated only by its own all-topics discovery request, so the probe
   observes the cluster without creating anything.
6. No new environment variable, no chart change, no contract change.

## Consequences

- A fresh cluster converges on its own: the first facility event creates the
  topic, the wait ends, the group joins from the earliest offset
  (`StartOffset: FirstOffset`, unchanged) and the report fills. No pod restart.
- A Kafka outage at boot no longer ends the consumer with dial errors: the wait
  retries (logging at most every ~10 s) while `/readyz` reports the broker down.
  A broker going away AFTER a successful boot is unchanged: the reader's error
  still returns from `Run` and the process logs `analytics consumer stopped`.
- The same gap exists on every other kafka-go group consumer in the fleet; each
  repository carries its own local copy of this wait (no shared module).

## Out of scope

- Any `/readyz` change (rejected: ADR 0039, decision 5).
- kafka-go's `WatchPartitionChanges` as the alternative: it triggers rebalances
  for every partition event, a broader behavioural change than waiting once at
  startup, and it was not verified against this defect.
- Topic creation by the service.
