---
status: accepted
date: 2026-12-08
---

# PDF metadata is saved as an incremental update, not a rewrite

## Context and Problem Statement

`pkg/pdf` must edit metadata in PDF files without corrupting page content.
The question is whether to rewrite the whole file or append a new revision.

## Considered Options

- Full rewrite: parse all objects, re-serialize, shed dead revisions
- Incremental update: append changed objects and a new cross-reference section

## Decision Outcome

Incremental update (ISO 32000-2 §7.5.6). Append the changed objects and a new
cross-reference section to the end of the file, so every byte of the original
survives. This matches what `pkg/epub` guarantees by copying untouched entries,
and it is cheaper: a metadata edit to a 300 MB scan writes a few kilobytes
after the copy, and no page content is ever parsed.

A full rewrite would shed dead revisions and could compact the file, but it
means parsing and re-serializing every object. Any object the writer
misunderstood, a font or an image, is then silently damaged. An update risks
only the objects it writes, which `Save` reads back before renaming into place.

### Consequences

The file grows by one small revision per save. A file whose cross-reference
data is broken is refused rather than repaired — appending to that would carry
the damage forward.
