---
id: sqs-consumer
kind: pattern
title: SQS consumer
status: approved
topics: [sqs, queue, retry, dead-letter, messaging]
languages: [go]
owners: [platform]
last_reviewed: 2026-10-01
related: [transactional-outbox, refund-flow]
reference_impls:
  - repo: acme/payments-api
    path: internal/messaging/consumer.go
    symbol: Consumer.Run
    kind: function
    ref: main
---
# SQS consumer

Build queue consumers with a bounded worker pool and an explicit retry policy.

## Retry policy

Use exponential backoff with jitter. Limit attempts to five before moving the
message to a dead-letter queue.

## Idempotency

Every handler must be idempotent. Store a deduplication key before applying
side effects; a duplicate delivery must not charge a customer twice.

## Dead-letter queue

Configure a dead-letter queue with a redrive policy. Alert when messages land
there and provide a replay procedure.

## Pitfalls

- A long visibility timeout hides stuck consumers.
- Retrying a non-retryable validation error wastes quota.
