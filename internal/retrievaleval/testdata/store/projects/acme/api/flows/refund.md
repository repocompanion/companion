---
id: refund-flow
kind: flow
title: Refund flow
status: approved
topics: [refund, reversal, payment, charge]
languages: [go]
owners: [payments]
last_reviewed: 2026-09-18
related: [sqs-consumer, payment-idempotency]
---
# Refund flow

When a customer requests a refund for a captured charge, the API validates the
charge and creates a refund record.

## Trigger

The support console or merchant API sends a refund request with an idempotency
key and the original charge id.

## Steps

1. Validate the charge and remaining refundable amount.
2. Persist the refund record and publish a refund requested event.
3. Call the payment provider to reverse the charge.
4. Update the refund state and notify the customer.

## Failure handling

If the payment provider rejects the reversal, queue a retry and notify support.
A failed refund is reviewed manually before it is retried again.
