---
id: use-sqs-async-jobs
kind: adr
title: Use SQS for async jobs
status: approved
topics: [sqs, queue, async, jobs]
languages: [go]
owners: [platform]
last_reviewed: 2026-03-10
related: [sqs-consumer]
---
# Context

Synchronous request handlers were doing slow work inline and timing out.

# Decision

Move background work onto SQS queues consumed by dedicated workers. Retry with
backoff and route poison messages to a dead-letter queue.

# Consequences

Operators need queue depth alarms and a replay procedure. Handlers must be
idempotent.
