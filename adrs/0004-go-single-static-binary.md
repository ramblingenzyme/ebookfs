---
status: accepted
date: 2026-04-29
---

# Go, single static binary

## Context and Problem Statement

The target hardware is small (home-server, ARM). The deployment model is one
static binary with no runtime dependencies.

## Considered Options

- Go
- Rust
- Interpreted language (Python, etc.)

## Decision Outcome

Go: solid 9P libraries exist, and it cross-compiles cleanly to ARM with
`CGO_ENABLED=0`.

### Consequences

A single static binary with no runtime deps. Cross-compilation is the default
deployment story rather than an afterthought.
