---
status: accepted
date: 2026-06-18
---

# One file per metadata field, instead of a single combined file

## Context and Problem Statement

Book metadata must be exposed for editing over 9P. The question is whether to
offer one file per field or a single combined file.

## Considered Options

- One combined `metadata` file (TOML or similar)
- One file per field (`title`, `rating`, `authors`, etc.)

## Decision Outcome

One file per field. Fits the "one file, one value" convention the rest of the
filesystem follows, avoids parsing a config file format on every write, and
each field only needs a few lines of setup. An earlier design used one combined
file for all fields; it added complexity without a real benefit.

### Consequences

More files in the namespace, but each is trivially readable and writable with
standard tools.
