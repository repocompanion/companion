---
id: api-versioning
kind: standard
title: API versioning
status: approved
topics: [api, versioning, compatibility, deprecation]
languages: [go]
owners: [platform]
last_reviewed: 2026-07-18
---
# API versioning

Version public APIs at the path or header and keep compatibility promises for
at least two minor releases.

## Deprecation

Announce deprecations in the changelog and response headers. Remove a version
only after clients have migrated and the sunset date has passed.
