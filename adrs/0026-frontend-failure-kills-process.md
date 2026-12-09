---
status: accepted
date: 2026-09-24
---

# A frontend that stops serving takes the whole process down

## Context and Problem Statement

Multiple frontends (9P, OPDS, planned HTTP) run in one process. The question
is what happens when one fails.

## Considered Options

- The failing frontend logs and the others continue (original OPDS behaviour)
- Rank frontends: 9P essential, catalog optional
- Any frontend returning from serving ends the process

## Decision Outcome

Any frontend returning from serving ends the process. Every frontend runs
under one startup path that starts them together, waits, and stops them
together. The first one to return ends the wait: the rest are shut down
against a shared deadline and the process exits non-zero.

The alternative (log and continue) means a process answering 9P with its
catalog port refusing connections looks healthy to init, to a supervisor
watching the main PID, and to anyone reading `systemctl status`. The failure
surfaces days later when a reader app cannot refresh, by which time the one log
line explaining it has rotated away.

Ranking the frontends was rejected for the same reason: it only moves the
question to which half-functioning process is acceptable, and that answer
changes every time a frontend is added.

### Consequences

A mistyped catalog port now takes the 9P mount down with it, where before the
mount kept working. Recovery is unchanged: fix the config and restart. A
supervisor turns the exit into a restart loop, which shows up the first time
anyone looks. Shutdown is bounded by the same deadline as the drain, so a
listener that will not return delays the exit by seconds rather than holding it
open.
