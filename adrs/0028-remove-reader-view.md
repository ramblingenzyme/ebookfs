---
status: accepted
date: 2026-10-25
---

# Remove reader/ view and export abstractions

## Context and Problem Statement

The `reader/` 9P view served as an export mechanism for syncing books to
e-readers via rsync. It supported optional KEPUB conversion through the
`Exporter` interface (with implementations for epub and kepub formats). The
OPDS frontend used a similar `Renderer` interface for serving book content.

Two problems emerged:

1. **Filename instability**: When book metadata changed (e.g., author names,
   title corrections), the exported filename in `reader/` would change,
   orphaning any progress or annotations stored against the old filename on the
   device. This made `reader/` unreliable as a stable rsync target.

2. **Format rigidity**: The `Exporter` abstraction hardcoded epub and kepub
   support. Adding new formats required extending the interface and all
   implementations, creating friction for format experimentation.

Meanwhile, OPDS matured as a more robust device sync mechanism. Unlike
`reader/`, OPDS serves books by ID rather than by derived filename, so metadata
changes don't break the sync relationship.

Supersedes [ADR-0009](0009-usb-rsync-sync.md) and [ADR-0017](0017-kepub-conversion.md).

## Considered Options

- Keep `reader/` with a filename-stability mechanism bolted on
- Remove `reader/` and the export interfaces, rely on OPDS for device sync

## Decision Outcome

Remove:

- The `reader/` 9P view and its associated view implementation
- The `Exporter` interface and its implementations (epub exporter, kepub cache)
- The `Renderer` interface from OPDS
- The `ReaderConfig` configuration (statuses filter, convert flag)
- The `OPDSConfig.Convert` flag
- All KEPUB conversion logic and dependencies

OPDS now serves the original epub files directly from the library, using the
`Library.Content()` method to access book content.

### Consequences

Simpler codebase with fewer abstraction layers. No KEPUB conversion overhead.
Stable device sync through OPDS (book IDs don't change with metadata). Reduced
configuration surface.

Breaking change: users who relied on `reader/` for rsync-based sync must
migrate to OPDS. KEPUB conversion is no longer available. The ability to filter
exported books by reading status is gone (OPDS serves all books). If KEPUB
conversion is needed, it can be handled by the reading device or external tools.
