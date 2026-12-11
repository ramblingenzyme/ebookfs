---
status: accepted
date: 2026-12-10
---

# An untitled PDF takes its upload's filename, written into the file

## Context and Problem Statement

A book needs a title and an author to be filed, and plenty of PDFs state
neither, where an epub nearly always has both. Refusing them, as an epub is
refused, would turn away most scans and exported documents.

## Considered Options

- Refuse the PDF, as an untitled epub is refused
- Derive the title from the stored path on every parse
- Write the upload's filename into the PDF as its title

## Decision Outcome

Ingest writes the upload's filename into the PDF as its title. A title has to
come from somewhere that survives a reindex, and this keeps the file the source
of truth (ADR-0012). Deriving it from the stored path would leave the file
untouched, but makes the directory name a metadata source.

A title of "Untitled" counts as missing, since cairo and others write it into
everything they produce, and the second such PDF would be refused as a
duplicate of the first.

A missing author reads as `Unknown` every time the file is parsed, so nothing
is written.

### Consequences

A signed PDF with no title is refused (ADR-0033), since it cannot be given one.
