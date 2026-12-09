---
status: accepted
date: 2026-07-21
---

# Only reindex on startup when the disk and the index actually disagree

## Context and Problem Statement

A full reindex re-parses every epub, so its cost grows with the size of the
library. The situation it protects against (something changing the files
outside of ebookfs) is rare.

Supersedes [ADR-0015](0015-full-reindex-on-startup.md).

## Considered Options

- Full rebuild on every startup (ADR-0015)
- Check each book's size, modified time, and filename against the index; rebuild
  only on mismatch

## Decision Outcome

Check-then-rebuild. Startup checks each book's size, modified time, and
filename against what the index has on record; if everything matches, nothing
is re-parsed. Anything that doesn't match still triggers the same full rebuild
as before, so the safety guarantee from ADR-0015 is unchanged; it's just
cheaper to confirm nothing needs to happen.

### Consequences

Startup is fast for unchanged libraries. The drift-detection heuristic must
cover all cases where files could differ from the index.
