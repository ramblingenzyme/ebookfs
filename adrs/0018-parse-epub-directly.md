---
status: accepted
date: 2026-06-26
---

# Parse and write epub files directly, without shelling out to Calibre

## Context and Problem Statement

Metadata editing requires reading and writing an epub's internal OPF. The
question is whether to shell out to `ebook-meta` or implement the parsing in
the binary.

## Considered Options

- Shell out to Calibre's `ebook-meta`
- Implement epub reading/writing directly in the binary

## Decision Outcome

Direct implementation. Reading and editing an epub's internal metadata (a
small XML file inside a zip) is a well-understood, self-contained problem.
ebookfs implements it directly rather than depending on Calibre's
`ebook-meta` tool.

### Consequences

The binary stays self-contained with no external tools required at runtime.
Edits are done carefully enough to preserve the epub's original structure.
