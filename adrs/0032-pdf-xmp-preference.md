---
status: accepted
date: 2026-12-08
---

# PDF metadata is read from XMP unless the information dictionary is newer, and Save makes both agree

## Context and Problem Statement

A PDF keeps metadata in two stores: its document information dictionary and
its XMP packet. ISO 32000-2 §14.3.4 leaves conflicts to the reader.

## Considered Options

- Always prefer the dictionary
- Always prefer XMP
- Prefer XMP unless the dictionary's `ModDate` is later than the packet's
  `MetadataDate`

## Decision Outcome

Prefer XMP, which PDF 2.0 makes the primary store. The exception is a
dictionary whose `ModDate` is later than the packet's `MetadataDate` — the
mark of a tool that knew only the dictionary and left the packet stale.

That rule makes the dates part of the data. `Save` sets both to the same
instant, which hands XMP back the win. So `Save` writes every field to each
store that disagrees with the book, not only the fields that changed.
Otherwise a stale XMP title would replace the newer dictionary title after an
unrelated edit. This departs from ADR-0025's "writes only what moved", but
only in which store a value is written to, never in the value. A save with
nothing changed still writes nothing.

The dictionary's `Author` is one string with no defined separator, so it is
read as a single author and never split. Several authors are joined with `; `
when written, as Acrobat does.

### Consequences

Both stores are always in sync after a save. Reads are deterministic: XMP wins
unless the dictionary is explicitly newer.
