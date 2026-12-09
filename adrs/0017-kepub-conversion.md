---
status: superseded by [ADR-0028](0028-remove-reader-view.md)
date: 2026-06-25
---

# Built-in conversion to Kobo's KEPUB format

## Context and Problem Statement

Kobo devices handle KEPUB better than plain EPUB — fewer formatting quirks and
no on-device conversion cost.

## Considered Options

- Serve plain EPUB and let the device convert
- Built-in conversion to KEPUB with an on-disk cache

## Decision Outcome

Built-in conversion. Uses `kepubify/v4` with an on-disk cache (per-book locks,
mtime-based staleness). The `reader/` view serves either the original epub or
the converted kepub, depending on config.

### Consequences

Conversion cache must be maintained. The `Exporter` interface and KEPUB
dependency are added to the codebase (superseded by ADR-0028).
