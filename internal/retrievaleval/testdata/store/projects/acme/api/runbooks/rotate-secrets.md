---
id: rotate-secrets
kind: runbook
title: Rotate API secrets
status: approved
topics: [secrets, rotation, credentials, incident]
languages: [go]
owners: [payments]
last_reviewed: 2026-07-30
---
# Rotate API secrets

Rotate provider and webhook signing secrets on a quarterly schedule or after a
suspected leak.

## Steps

1. Create the new secret in the secret manager.
2. Deploy the service so both old and new secrets are accepted.
3. Switch traffic to the new secret and remove the old value.
