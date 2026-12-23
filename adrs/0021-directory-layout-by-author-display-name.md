---
status: amended by [ADR-0041](0041-each-format-chooses-the-directory-its-books-are-grouped-under-comics-group-by-series.md)
date: 2026-07-15
---

# Directory layout: group by author display name

## Context and Problem Statement

Books need a on-disk folder structure. Calibre's convention uses an
"author sort name" (`Author, Sort/Title (id)/`) which requires metadata that
epubs rarely carry.

## Considered Options

- Calibre-style: `Author, Sort/Title (id)/`
- Display name: `Author/Title (id)/`

## Decision Outcome

Group by the author's display name. Epubs rarely carry the extra "sort name"
metadata Calibre needs for the sort-key layout, and there's no reliable way to
guess it. Co-authored books use `Alice & Bob/Title (id)/`.

### Consequences

The `by-author/` 9P view groups by display name too. Every epub stays
self-describing, so any tool including Calibre can re-import with full metadata
intact; only the extra bits ebookfs tracks (status, rating, tags, ids) live
outside the epub and would need separate migration.
