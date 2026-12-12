---
status: accepted
date: 2026-04-29
---

# Filesystem as source of truth, SQLite as a derived index

## Context and Problem Statement

A library needs persistent metadata storage. The question is whether the
database or the filesystem holds the authoritative data.

## Considered Options

- Database as source of truth (Calibre's model)
- Filesystem as source of truth with SQLite as a derived cache

## Decision Outcome

The filesystem is the source of truth; SQLite is a derived index. This keeps
memory and disk I/O low on small hardware: nothing needs to be rebuilt in
memory on a cold start.

### Consequences

The library survives ebookfs being retired: the files are the real data, the
index is just a cache. The index can always be rebuilt from the filesystem.
