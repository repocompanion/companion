---
id: payment-idempotency
kind: standard
title: Payment idempotency
status: approved
topics: [idempotency, payments, duplicate, messages, keys]
languages: [go]
owners: [payments]
last_reviewed: 2026-08-22
---
# Payment idempotency

Require an idempotency key on every charge request. Store the key, request hash
and response before returning to the caller.

## Duplicate messages

A duplicate message must return the original result instead of charging the
customer again. Keep keys long enough for the provider retry window.

## Failure handling

If the provider times out, retry with the same key. Never generate a new key
for an automatic retry.
