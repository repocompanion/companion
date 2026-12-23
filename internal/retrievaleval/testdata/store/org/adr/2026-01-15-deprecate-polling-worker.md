---
id: legacy-polling-worker
kind: adr
title: Deprecate polling worker
status: deprecated
superseded_by: use-sqs-async-jobs
topics: [polling, worker, queue]
languages: [go]
owners: [platform]
last_reviewed: 2026-01-15
---
# Context

The old polling worker queried the orders table every second.

# Decision

Deprecated in favor of SQS consumers. New services must not use polling.
