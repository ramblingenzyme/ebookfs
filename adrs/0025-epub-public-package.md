---
status: accepted
date: 2026-09-21
---

# The epub file format is a public package; the library's model stays out of it

## Context and Problem Statement

Reading and writing an epub's metadata is general-purpose work. It round-trips
foreign metadata, honours the §5.5.5 modification stamp, handles the EPUB 2/3
split, and refuses signed and encrypted files. None of that needs to know what
a reading status is, though it had come to anyway: `opf` and `ncx` built a
`book.Bib` and took an `edits.Edits`, a struct carrying `Status`, `Rating` and
`Tags`, three fields no EPUB file holds.

## Considered Options

- Leave it internal and merely swap the type names
- Extract `pkg/epub` as a standalone public package with no ebookfs imports

## Decision Outcome

`pkg/epub` is a public package that imports nothing of ebookfs's model and
reports what the file says, with nothing rejected and nothing defaulted. A
domain-free utility, such as atomic file writes, is fine to import, since it
carries no library concept into the format. `pkg/library/internal/epub`
translates, and holds the rules that are ebookfs's rather than the format's: a
book needs a title and authors to be filed, a malformed series position still
displays as `1`, a retitled book drops its stale sort title.

The public API is exported struct fields and a `Save` that writes only what
moved, rather than the bulk `Edits` the library uses. "Not mentioned" becomes
"unchanged since Open", which deletes the pointer-per-field encoding and
computes the NCX sync flag instead of tracking it.

### Consequences

A `v1.0.0` tag binds a second package. Re-asserting a value the file already
carries no longer repairs the document, so an edit that changes nothing now
changes nothing at all.
