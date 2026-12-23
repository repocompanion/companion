---
id: checkout-flow
kind: flow
title: Checkout flow
status: approved
topics: [checkout, cart, payment, order]
languages: [go]
owners: [payments]
last_reviewed: 2026-09-08
---
# Checkout flow

The storefront collects a cart, calculates tax and creates a payment intent.

## Steps

1. Validate the cart and price the items.
2. Create the payment intent with the provider.
3. Confirm the order after the provider confirms the capture.
