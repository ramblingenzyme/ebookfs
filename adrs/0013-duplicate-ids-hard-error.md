---
status: accepted
date: 2026-05-19
---

# Duplicate ids found during a reindex are a hard error, never auto-renumbered

## Context and Problem Statement

During a reindex, two directories may claim the same book id (from a restored
backup, a manual copy, or a partial write). The question is whether to recover
automatically.

## Considered Options

- Auto-renumber the duplicate and continue
- Refuse to start, report the conflict to the user

## Decision Outcome

Hard error. A duplicate id almost always means something went wrong outside
ebookfs. Silently renaming it out of the way could break anything that already
refers to that book by id. Better to stop and let the user sort it out.

### Consequences

The user must resolve the conflict manually before the server starts. No
automatic recovery path.
