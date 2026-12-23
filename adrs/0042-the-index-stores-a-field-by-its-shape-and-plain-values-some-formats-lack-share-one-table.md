---
status: accepted
date: 2026-12-20
---

# The index stores a field by its shape, and plain values some formats lack share one table

## Context and Problem Statement

Formats hold different fields (ADR-0040). A new format should be able to add
its own without a schema change, and filters should still query them by value.

## Considered Options

- A column per field on the books table
- A table per format
- A JSON column on the books table
- One table of named, ordered values for every field
- Storage by shape, with one such table for plain values only

## Decision Outcome

Storage by shape:

- A single plain value every format has is a column on the books table. Sort
  title is one too, though some formats lack it, since the default listing
  sorts by it.
- A list of plain strings, or a plain value some format lacks, goes in one
  shared table of book, field name, position and value.
- A list whose values have several parts, such as a contributor's name and
  role, gets its own table.

An author's sort name belongs to the book's author row. Two books can give one
author different sort names, and the library has no canonical one.

A column per field changes the schema with every format. A table per format
makes a filter a union over all of them. SQLite cannot index JSON by value
without a generated column per field. One table for everything would pack a name
and role into one string, which no index can search by part.

A name in the shared table means the same thing in every format, so a filter
matches books of any format. A format may not reuse a name the library stores
for its own fields.

### Consequences

A new format's plain fields need no schema change, but a field with several
parts needs a table. Values in the shared table are text, so a number that does
not parse on read is logged and dropped.
