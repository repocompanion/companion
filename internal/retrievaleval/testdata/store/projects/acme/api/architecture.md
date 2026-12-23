---
id: payments-api-architecture
kind: project-doc
title: Payments API architecture
status: approved
topics: [architecture, components, dependencies, database, queue, payments]
languages: [go]
owners: [payments]
last_reviewed: 2026-09-12
related: [sqs-consumer, refund-flow]
---
# Payments API architecture

## Components

The API process serves HTTP and gRPC requests. A separate worker process owns
queue consumers and scheduled jobs.

## Request flow

Requests pass through authentication, validation and a domain service before
touching the database.

## Data stores

Postgres stores charges, refunds and idempotency keys. Redis caches provider
metadata for a short time.

## Async processing

Background jobs publish to SQS. Consumers use the SQS consumer pattern and
send poison messages to the dead-letter queue.

## Dependencies

The service calls the payment provider over HTTP and the ledger service over
gRPC. Both clients have timeouts and circuit breakers.

## Trade-offs

Keeping the API and worker in one binary simplifies deployment but requires
separate queue depth alerts.
