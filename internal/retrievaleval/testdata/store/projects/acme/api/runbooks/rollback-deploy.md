---
id: rollback-deploy
kind: runbook
title: Roll back a deployment
status: approved
topics: [deploy, rollback, incident, release]
languages: [go]
owners: [payments]
last_reviewed: 2026-09-22
---
# Roll back a deployment

Use this procedure when a bad deployment causes elevated errors or latency.

## Steps

1. Freeze further releases in the pipeline.
2. Redeploy the previous green image tag to all clusters.
3. Verify error rate, latency and queue depth return to baseline.
4. Record the incident timeline and the bad release version.
