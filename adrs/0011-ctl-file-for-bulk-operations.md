---
status: accepted
date: 2026-05-19
---

# A `ctl` file at the root handles bulk operations

## Context and Problem Statement

Operations like renaming an author everywhere or merging tags touch many books.
Doing them field-by-field over 9P costs dozens of round-trips.

## Considered Options

- Client-side loop: open and write each affected file individually
- A single `ctl` file that accepts commands and reports results

## Decision Outcome

A `ctl` file at the root. Write a command, read back the result — a common
Plan 9 pattern. Avoids needing dozens of round-trips over 9P for operations
that touch many books at once.

### Consequences

Bulk operations are one round-trip. The `ctl` file is a command interface
inside a filesystem, which is idiomatic for Plan 9 but unusual elsewhere.
