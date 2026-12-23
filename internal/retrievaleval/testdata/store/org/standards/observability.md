---
id: observability
kind: standard
title: Observability
status: approved
topics: [observability, logging, metrics, tracing, alerting]
languages: [go]
owners: [sre]
last_reviewed: 2026-10-10
related: [http-client]
---
# Observability

Every service emits structured logs, metrics and traces with a stable service
name and environment label.

## Logging

Write JSON logs with a request id, trace id and tenant id where applicable.
Never log card numbers, access tokens or full request bodies.

## Metrics

Track RED metrics for every endpoint and USE metrics for every dependency.
Use low-cardinality labels; never put a user id or event id in a metric label.

## Dashboards

Dashboards show request rate, error rate, latency and saturation for each
service. Include a panel for queue depth and dead-letter queue arrivals.

## Trace context propagation

Propagate W3C traceparent and tracestate headers across service boundaries.
Start a span for every inbound request, outbound call and database query.
Sample errors and slow requests at a higher rate than successful requests.

## Alerting on retries

Alert when retries exceed the expected budget or when a consumer parks a
message in the dead-letter queue. Page only for customer-visible impact.

## Deployment notes

Deploy the sidecar before enabling trace export. Roll out collectors one
cluster at a time and watch the ingest pipeline lag for ten minutes.

## Cost controls

Aggregate low-value access logs at the edge before shipping them. Keep error
and slow-request traces longer than routine success traces.

## Review checklist

- [ ] Service name and environment labels are present on all telemetry.
- [ ] No secret or personal data is written to logs or span attributes.
- [ ] Alerts link to a runbook and have an owner.
- [ ] Dashboards were checked during the last game day.
- [ ] Retention settings match the data classification of the service.
- [ ] Local development can run without the production collector.
- [ ] Sampling does not hide errors from the alerting pipeline.
- [ ] Queue depth metrics include dead-letter queue arrivals.
