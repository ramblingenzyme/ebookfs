---
status: accepted
date: 2026-12-24
---

# A CBZ with no ComicInfo.xml or no title is accepted, titled from its file name

## Context and Problem Statement

Amends [ADR-0040](0040-the-core-book-fields-are-the-ones-every-format-reads-and-writes-each-format-declares-the-others-it-writes.md).

ADR-0040 refuses a CBZ without a ComicInfo.xml at ingest. Many comics have
none: of the four on the maintainer's disks, three have no ComicInfo.xml, and
the fourth has one with a series but no title or issue number. All four would
be refused until another tool tagged them.

## Considered Options

- Keep refusing them
- Accept them, and create the ComicInfo.xml on save
- Accept them, and guess the series and number from the file name too

## Decision Outcome

Accept them, and create the ComicInfo.xml on save. An edit then has somewhere to
go, which is what ADR-0040's refusal protected.

A comic with no title is titled from its series and issue number, such as
"Saga #12". One missing either takes the name of the uploaded file, as a PDF
does, and ingest saves that title into the comic. One with no title and no
upload name is still refused.

Guessing more from the file name was rejected. Release names follow no one
pattern, and a wrong series or number files the comic in the wrong place and
can refuse it as a duplicate.

### Consequences

Ingesting an untagged comic changes the file, since its title is written into a
new ComicInfo.xml.

A comic with no series and number is filed under its writers, or Unknown, by
ADR-0041, until an edit supplies them.

A comic added by hand to the library directory with no title and no series and
number has no upload name, so a reindex skips it.
