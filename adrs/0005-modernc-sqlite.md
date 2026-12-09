---
status: accepted
date: 2026-04-29
---

# `modernc.org/sqlite` instead of `mattn/go-sqlite3`

## Context and Problem Statement

SQLite is the index backend, and the project targets ARM with
`CGO_ENABLED=0`. The question is which Go SQLite driver to use.

## Considered Options

- `mattn/go-sqlite3` (cgo binding)
- `modernc.org/sqlite` (pure Go transpilation)

## Decision Outcome

`modernc.org/sqlite`: a pure-Go SQLite driver, so no C compiler is needed and
cross-compiling to ARM stays simple.

### Consequences

`CGO_ENABLED=0` works everywhere without a C toolchain on the build host.
