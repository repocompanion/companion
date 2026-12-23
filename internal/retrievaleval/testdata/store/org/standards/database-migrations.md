---
id: database-migrations
kind: standard
title: Database migrations
status: approved
topics: [database, migration, schema, rollback]
languages: [go]
owners: [platform]
last_reviewed: 2026-09-01
---
# Database migrations

Apply every schema change through a reviewed migration file checked into the
service repository.

## Expand and contract

Ship additive changes first. Backfill data in a separate job, then remove the
old column or table in a later migration after readers stop using it.

## Rollback

Every migration must have a tested rollback or a documented forward-fix plan.
Take a backup before rewriting large tables and lock the table for a short
window only.

## Reviews

Include the query plan for indexes and explain how the migration behaves on the
largest table in production.
