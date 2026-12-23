---
id: http-client
kind: pattern
title: HTTP client
status: approved
topics: [http, client, timeout, circuit-breaker]
languages: [go]
owners: [platform]
last_reviewed: 2026-09-20
---
# HTTP client

Wrap every outbound call with a timeout and a circuit breaker.

## Tracing headers

Propagate trace context headers on every outbound request.

## Retries

Retry only idempotent requests and cap the total deadline across attempts.
