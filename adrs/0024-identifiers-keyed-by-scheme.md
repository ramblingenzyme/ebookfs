---
status: accepted
date: 2026-09-02
---

# Identifiers are keyed by scheme, with the XML id only as a fallback

## Context and Problem Statement

A `dc:identifier`'s XML id is a document-local handle chosen by whoever
produced the file (`pub-id`, `BookId`, `uuid_id`) and says nothing about what
the value is. Keying by it left the index's `scheme` column meaningless, with
books filed under `pub-id` where they belonged under `isbn`.

## Considered Options

- Key by the XML id attribute (original behaviour)
- Derive the scheme from where the file states it, fall back to `urn:`
  namespace, use id only as last resort

## Decision Outcome

Derive the scheme from wherever the file states it. Each EPUB version has its
own place to say it, and failing those the value's own `urn:` namespace, which
is as explicit as any attribute. The id stays the last resort because dropping
an identifier nothing can name would lose data, and an id at least tells two
unnamed ones apart where a shared bucket would not. An element carrying no id
either is keyed `unknown`, numbered `unknown-2` onwards so the second is not
lost to the first. Only one value fits per scheme (`UNIQUE (book_id, scheme)`),
and the first in document order wins.

### Consequences

No migration was needed: the index is derived from the filesystem
(ADR-0002), so bumping the schema version re-derives every row from the epub
files themselves.
