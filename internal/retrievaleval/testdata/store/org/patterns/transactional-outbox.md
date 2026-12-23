---
id: transactional-outbox
kind: pattern
title: Transactional outbox
status: approved
topics: [outbox, events, relay, database, postgres]
languages: [go]
owners: [platform]
last_reviewed: 2026-09-15
related: [sqs-consumer]
---
# Transactional outbox

Write domain changes and outbox rows in one database transaction so an event is
never lost when the process crashes.

## Relay worker

A relay worker polls pending outbox events in order and publishes them to the
message broker. Keep the batch small and track a cursor per partition.

## Idempotent delivery

Deliver events at least once and make consumers deduplicate by event id.
Consumers must tolerate duplicate events and out-of-order retries.
