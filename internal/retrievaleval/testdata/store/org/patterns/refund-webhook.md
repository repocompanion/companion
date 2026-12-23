---
id: refund-webhook
kind: pattern
title: Refund webhook handler
status: approved
topics: [webhook, refund, signature, retry]
languages: [go]
owners: [payments]
last_reviewed: 2026-08-10
---
# Refund webhook handler

Receive provider webhooks on a dedicated endpoint and acknowledge them quickly.

## Signature verification

Verify the provider signature before reading the payload. Reject unsigned
requests and never log the raw secret header.

## Retry

Store the event id before processing so a redelivered webhook is a no-op.
