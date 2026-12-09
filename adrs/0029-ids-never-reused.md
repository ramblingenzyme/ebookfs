---
status: accepted
date: 2026-11-09
---

# Book ids are never reused

## Context and Problem Statement

The index's auto-increment sequence is lost when the index is rebuilt, and a
rebuild seeds it from the ids still on disk. Without a floor, deleting the
newest book and reindexing would hand its id to the next ingest.

## Considered Options

- Rely on the index's auto-increment sequence (lost on rebuild)
- Persist a `.last-id` file recording the highest id ever issued

## Decision Outcome

`.last-id` beside the books records the highest id ever issued. The file is the
one piece of state the index cannot derive from the epubs (ADR-0002): a backup
that drops it silently breaks the guarantee.

### Consequences

`.last-id` must be backed up alongside the epub files. Losing it means ids can
be reassigned, breaking external references.
