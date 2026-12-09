---
status: accepted
date: 2026-11-27
---

# PDF series, sort title and author sort use calibre's XMP namespace

## Context and Problem Statement

A PDF has no standard property for a series, a sort title or an author's
sort name. ebookfs replaces calibre (ADR-0001), so the libraries arriving here
are calibre's.

## Considered Options

- PRISM (no series property in common use)
- A namespace of our own (no other tool would read it)
- Calibre's XMP namespace (`calibre:series`, `calibre:title_sort`,
  `calibre:author_sort`)

## Decision Outcome

Calibre's XMP namespace. calibre writes `calibre:series` (with the position in
a `calibreSI:series_index` qualifier), `calibre:title_sort` and
`calibre:author_sort` into every PDF it edits. `pkg/pdf` reads and writes
those, so the file stays the source of truth (ADR-0012) rather than pushing a
PDF's series into `meta.toml`, and calibre reads back what ebookfs writes.
`pkg/epub` already relies on calibre's convention the same way for EPUB 2.

calibre's author sort is one string for all the authors, such as
`Pratchett, Terry & Kidby, Paul`. `pkg/pdf` reports it as that one string,
since nothing in the file says how to split it. Splitting it into per-author
sort names, if the names line up, is the library's rule, not the format's.

### Consequences

Interoperable with calibre for PDF metadata. Depends on calibre's namespace
convention remaining stable.
