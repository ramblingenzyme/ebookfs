---
status: accepted
date: 2026-05-19
---

# The epub's own internal metadata is the source of truth; `meta.toml` only stores what doesn't belong there

## Context and Problem Statement

E-readers read metadata from inside the epub file. The question is whether to
keep bibliographic data in a sidecar or rewrite the epub itself on each edit.

## Considered Options

- Calibre's model: separate `metadata.opf` sidecar, write into epub on export
- Rewrite the epub's internal OPF on every metadata edit

## Decision Outcome

The epub's internal OPF is canonical for bibliographic metadata. Every
e-reader, including the Kobo, reads metadata from inside the epub, so an edit
has to update the real file, not a sidecar next to it. Calibre keeps a separate
`metadata.opf` and only writes it into the epub on export, so the epub itself
can go stale between edits and exports. ebookfs accepts the extra cost of
rewriting the epub on every metadata edit so that the file you'd get from `cp`
or `rsync` is always accurate.

### Consequences

`meta.toml` only holds what genuinely has nowhere else to live: the internal
id, reading status, rating, and custom tags. Each metadata edit rewrites the
epub file.
