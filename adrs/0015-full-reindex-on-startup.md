---
status: superseded by [ADR-0022](0022-reindex-only-on-drift.md)
date: 2026-06-07
---

# Rebuild the index from disk on every startup

## Context and Problem Statement

The SQLite index can drift from the filesystem if files are changed outside
ebookfs. The question is when to detect and repair that drift.

## Considered Options

- Rebuild the full index from disk on every startup
- Trust the index and skip rebuilds

## Decision Outcome

Full rebuild on every startup. Simple and safe: since the index is just a
cache of the filesystem, throwing it away and rebuilding it every time
guarantees it can never drift. Fine at realistic library sizes.

### Consequences

Startup cost grows linearly with the library. Doesn't scale indefinitely
(superseded by ADR-0022).
