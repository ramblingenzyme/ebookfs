---
status: accepted
date: 2026-04-29
---

# Each book gets its own directory of individual files

## Context and Problem Statement

The 9P namespace must expose book metadata for editing. The question is the
granularity of the exposed objects.

## Considered Options

- One file per book with combined metadata
- One directory per book with one file per field

## Decision Outcome

One directory per book, one file per metadata field. Matches how Plan 9
filesystems are usually designed, and makes editing first-class. Any text
editor can open `title` or `rating` and save changes, no special client
needed.

### Consequences

The 9P namespace has many small files rather than a few large ones. Navigation
costs more round-trips for multi-field operations (mitigated by ADR-0011).
