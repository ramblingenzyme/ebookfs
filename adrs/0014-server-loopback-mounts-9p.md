---
status: accepted
date: 2026-05-19
---

# The server also mounts its own 9P share back onto itself

## Context and Problem Statement

Local tools (scripts, LazyLibrarian) want to drop a file into `inbox/` but
don't speak 9P natively. The question is how to expose `inbox/` locally without
compromising the 9P-only ingestion contract.

## Considered Options

- A separate local write path that bypasses 9P
- The server loopback-mounts its own 9P export

## Decision Outcome

Loopback mount. Lets local tools and scripts drop a file straight into
`inbox/` like any other folder, without needing to speak 9P themselves, while
everything still goes through the same 9P code path underneath.

### Consequences

Local and remote clients share one code path. Requires the mount helper
described in `docs/deployment.md`.
