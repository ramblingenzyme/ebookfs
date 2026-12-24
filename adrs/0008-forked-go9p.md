---
status: superseded by [ADR-0044](0044-serve-9p-with-a-small-server-of-our-own-on-9fans-net-go-plan9.md)
date: 2026-05-17
---

# Forked `knusbaum/go9p` for the 9P server

## Context and Problem Statement

A Go 9P library is needed to build a synthetic filesystem. The question is
which one and whether to contribute upstream.

## Considered Options

- `hugelgupf/p9`
- `knusbaum/go9p` (upstream)
- `knusbaum/go9p` (fork)

## Decision Outcome

Fork `knusbaum/go9p`. Its API is simpler to build a synthetic filesystem on
top of than the alternatives. The fork (`ramblingenzyme/go9p`) is imported
directly in `go.mod` as `v0.25.1`, and carries a couple of small fixes on top
of upstream.

### Consequences

The fork must be maintained alongside upstream. The `go.mod` has a direct
dependency on the personal fork.
