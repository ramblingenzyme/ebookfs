---
status: amended by [ADR-0043](0043-a-cbz-with-no-comicinfo-xml-or-no-title-is-accepted-titled-from-its-file-name.md)
date: 2026-12-20
---

# The core book fields are the ones every format reads and writes; each format declares the others it writes

## Context and Problem Statement

The library's book record holds the fields an OPF does. A PDF has no
contributor roles, and a CBZ's ComicInfo.xml has no rights or sort title and
credits people only by a fixed list of roles. An edit to a field the format
cannot hold is accepted, then lost in the write.

## Considered Options

- Keep epub's fields, and let each format drop what it cannot write
- Shrink the record to the fields every format can write
- Keep the union of the fields, with a core every format writes and each format
  declaring the others it writes

## Decision Outcome

The union. Dropping fields loses an edit the caller was told succeeded.
Shrinking the record takes sort titles, rights and contributors away from the
books that hold them.

- **Core, read and written by every format:** title, authors, series and its
  position, language, publisher, description, subjects.
- **Written only by a format that declares it:** sort title, rights, an
  author's sort name, contributors, contributor roles, cover.
- **Read-only:** publication date, identifiers.
- **Format-owned:** a value only one format holds, such as a comic's volume. It
  stays out of the core, and its format declares whether it is written.

Each format also checks an edit's values, since holding a field does not mean
holding every value: ComicInfo.xml separates writers with commas, so a name
containing one reads back as two people. Both checks run before the file is
opened. What a format cannot hold is refused with a field error, never trimmed
to fit.

### Consequences

CBZ support has to save ComicInfo.xml. A CBZ without one is refused at ingest
as an invalid book.

A frontend can offer the core fields on any book and ask which others it
accepts, but learns of a bad value only from the error. Copying contributors
from an epub to a PDF fails until the roles are removed.

A hook that amends a record before commit is told which fields the format
writes, which changes the public hook interface.
