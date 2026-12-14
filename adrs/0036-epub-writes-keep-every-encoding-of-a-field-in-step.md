---
status: accepted
date: 2026-12-15
---

# EPUB writes keep every encoding of a field in step

## Context and Problem Statement

EPUB 3 records the series and sort title with a `belongs-to-collection` meta
and `file-as` refinements. EPUB 2 has no standard mechanism, so calibre writes
its own metas: `calibre:series`, `calibre:series_index` and
`calibre:title_sort`. Real files carry both encodings, in either version, and
they often disagree. calibre reads its own metas first. This package reads the
EPUB 3 encoding first. Whichever encoding an edit leaves stale wins in one of
the two readers.

## Considered Options

- Write the version's native encoding and delete the other
- Write the native encoding, and rewrite any other encoding the file already
  holds

## Decision Outcome

Rewrite every encoding the file holds. An EPUB 2 package always gets the
calibre metas, its only mechanism, plus any EPUB 3 slot it already had. An
EPUB 3 package always gets the refinement or collection, and its calibre metas
only if it already had them, so a book calibre never touched gains none.

Deleting the other encoding also ends the disagreement, but it removes
metadata the edit did not ask to change, and a tool that reads only that
encoding loses the field.

### Consequences

A field with a calibre encoding writes both halves, and the fixtures cover a
file holding both. An EPUB 2 book edited here gains calibre metas. A file
keeps its calibre metas once it has them.
