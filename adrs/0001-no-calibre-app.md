---
status: accepted
date: 2026-04-29
---

# No Calibre app, no Calibre-Web

## Context and Problem Statement

The obvious starting point for an ebook library is Calibre or its web
front-end. The question is whether to build on top of either.

## Considered Options

- Calibre desktop application
- Calibre-Web (web UI over a Calibre library)
- No Calibre dependency at runtime

## Decision Outcome

Neither Calibre app nor Calibre-Web. Calibre-Web still needs Calibre's own
runtime and database underneath, so it doesn't remove the dependency, it only
hides it behind a web UI.

### Consequences

ebookfs doesn't use any Calibre tooling at runtime. The binary is
self-contained.
