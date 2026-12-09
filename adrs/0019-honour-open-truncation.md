---
status: accepted
date: 2026-07-04
---

# Editing a list field (authors, tags) respects how the client opened the file

## Context and Problem Statement

Some 9P clients signal "truncate on open" (`OTRUNC`, like a shell `>`
redirect) and some don't. The question is how to handle both without a
special protocol.

## Considered Options

- Always overwrite the list
- Always append
- Honour the `OTRUNC` signal: truncate means replace, no-truncate means
  append

## Decision Outcome

Honour the open-mode signal. When `OTRUNC` is given, the write buffer starts
empty (overwrite). Otherwise, the buffer seeds from the current value so
writing at the end appends. Clients that don't send `OTRUNC` (Linux v9fs on
9P2000) are handled by seeding from the current value.

### Consequences

Both `echo new > authors` (replace) and `echo new >> authors` (append) behave
as expected from a normal file. Validation and atomicity still flow through
the normal close path.
