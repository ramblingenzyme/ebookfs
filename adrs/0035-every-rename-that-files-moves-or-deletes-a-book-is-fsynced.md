---
status: accepted
date: 2026-12-15
---

# Every rename that files, moves or deletes a book is fsynced

## Context and Problem Statement

Ingest renames the staged upload into the tree, an edit that changes a title
or author renames the book's directory, and delete renames it into
`.trash/`. A rename reaches disk only once its directory is fsynced. Ingest
deletes the staged upload as soon as the rename returns, so a crash before the
directory reaches disk loses the book from both places.

## Considered Options

- Let the filesystem persist renames in its own time
- Fsync the parent directory of every rename, mkdir and trash move, at both
  ends of a rename

## Decision Outcome

Fsync both ends. The cost is a directory fsync or two per ingest, move or
delete, which is small next to parsing and rewriting the epub. Without it,
a power cut moments after an upload is acknowledged can lose the book outright.

A failed directory fsync is logged rather than returned. The rename has
already happened, and callers read an error as "nothing moved", so returning
it would make ingest delete the book it just filed.

### Consequences

Every path that creates, renames or removes something in the tree goes through
the fsyncing helpers. No test catches one that does not, since only a crash
shows the difference, so review is the only guard.
