---
status: accepted
date: 2026-04-29
---

# 9P is the only protocol for reading and writing the library (V1)

## Context and Problem Statement

A client/server library needs a protocol contract. The question is which
protocols to support for library mutations.

## Considered Options

- HTTP REST API
- gRPC
- 9P filesystem only

## Decision Outcome

9P is the only protocol for reading and writing the library. Keeps the
client/server contract small and language-agnostic: anything that can mount a
9P filesystem can use the library. There's no HTTP or gRPC API for adding,
editing, or deleting books.

### Consequences

The OPDS catalog added later serves reads only (by nature of the protocol), so
9P remains the only write path. An HTTP API frontend is planned that will end
that exclusivity.
