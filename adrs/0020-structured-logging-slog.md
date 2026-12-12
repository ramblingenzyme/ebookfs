---
status: accepted
date: 2026-07-11
---

# Structured logging via Go's `log/slog`

## Context and Problem Statement

The project needs configurable log levels and optional JSON output for
structured queries.

## Considered Options

- stdlib `log` (current state, no levels or structure)
- A third-party logger (zerolog, zap, etc.)
- Go's `log/slog` (stdlib, structured, pluggable handlers)

## Decision Outcome

`log/slog`. Started with the basic `log` package since logging wasn't a
priority early on; moved to `slog` once configurable log levels and JSON output
were needed. The switch was mechanical, as expected.

### Consequences

No third-party logging dependency. Levels and format are config-driven.
