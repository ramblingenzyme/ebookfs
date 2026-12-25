---
status: proposed
date: 2026-12-24
---

# Serve 9P with a small server of our own on 9fans.net/go/plan9

## Context and Problem Statement

Replaces [ADR-0008](0008-forked-go9p.md).

The `go9p` fork models a filesystem as a mutable tree of directory and file
objects held in memory (`StaticDir`). Keeping that tree in step with the library
across eight views (`books/`, `by-author/`, `by-series/`, `by-tag/`,
`by-subjects/`, `by-status/`, `by-id/`, `recent/` plus `search/`) required a
second in-memory book registry, per-view diffing and unmoved-entry hooks,
per-connection fid maps, and a separate Go query evaluator mirroring SQLite's
`Search`.

The fork also breaks 9P2000 in ways `plan9port` clients (`9pfuse` and `9p`, our
primary mount path) hit directly:

- It handles each message on its own goroutine, so a pipelined `Twalk` can
  overtake the `Tclunk` that frees its fid number.
- Each file node has one parent pointer, so `..` from a book directory leads to
  whichever listing added it last rather than the listing the client walked
  through.
- It stores any `Twstat` rename or chmod a client sends in its own in-memory
  tree.
- It still sends the reply to a flushed request after `Rflush`.
- It closes nothing when a client disconnects, leaking open book readers and
  staged uploads.
- Its start and shutdown paths race on listener and connection teardown.

What should serve the 9P2000 namespace instead?

## Considered Options

- Fix the `go9p` fork
- `lionkov/ninep` (`srv.Srv` or `srv.Fsrv`)
- `hugelgupf/p9`
- A server of our own, built on the wire types in `9fans.net/go/plan9`, serving
  virtual directory and file nodes

## Decision Outcome

A server of our own in `internal/ninep`, built on `9fans.net/go/plan9`, serving
virtual `Dir`, `File` and `Handle` nodes evaluated on demand.

- **Why not fix the `go9p` fork:** fixing the races and protocol bugs means
  rewriting both its connection loop and its stateful tree while keeping an
  eager tree-mutation API ebookfs exists to shed.
- **Why not `lionkov/ninep`:** it has seen recent work and offered a real
  upstream that could accept fixes, unlike our fork. However, its high-level
  `srv.Fsrv` repeats `go9p`'s stateful in-memory tree with a single `Parent`
  pointer per file. Its lower-level `srv.Srv` avoids that tree, but still leaves
  virtual node routing, `..` walk-path tracking and `Close`/`Discard` lifecycles
  to us, while adding a new external dependency with `.u`/`.L` dialect surface
  we do not use and open bugs we would have to work around or fix upstream for
  little code saved over `9fans.net/go/plan9`.
- **Why not `hugelgupf/p9`:** it speaks `9P2000.L` only, which `plan9port`'s
  `9pfuse` and `9p` do not speak.
- **Why `9fans.net/go/plan9`:** it is already a direct dependency and provides
  `Fcall` and `Dir` marshalling for all 13 `9P2000` request types. The server
  loop, fid table and tests fit in a few hundred lines under our direct control.

One goroutine per connection reads requests and mutates the fid table in wire
arrival order, so pipelined `Tclunk` and `Twalk` sharing a fid number cannot
race. File operations run concurrently across fids and sequentially within one
fid. Each fid records the path of nodes it walked so `..` always returns the way
the client came. Handles separate `Close` (commit on `Tclunk`) from `Discard`
(abandon on disconnect, `Tversion` or `Tremove`).

Listings derive disambiguated names lazily from an immutable in-memory book
snapshot invalidated on library events (avoiding a full SQLite scan on every
path walk), while `search/` runs queries directly against `Library.Search` in
SQLite.

### Consequences

Good:

- Drops `github.com/ramblingenzyme/go9p` and its transitive dependencies, and
  removes the `StaticDir` synchronization layer (`BookRegistry`, `BookView`,
  `Unmoved` and per-view tree diffing).
- `9pfuse` and `9p` pipelined fid reuse, `..` across shared listings, `Twstat`
  refusal, `Tflush` ordering, graceful shutdown and disconnect cleanup all work
  by construction and are covered by wire-level tests.
- `search/` answers from SQLite's `Library.Search`, removing the reason
  `Query.Matches` had to mirror SQL filters in Go.

Bad:

- 9P2000 protocol compliance is ours to maintain. `wire_test.go` and
  `internal/ninep` test the wire contract directly.
- A client that disconnects without clunking a writable file loses buffered
  writes; an interrupted `inbox/` upload is discarded rather than ingested half
  written.
- `Tflush` waits for an in-flight operation to finish before sending `Rflush`
  rather than cancelling it mid-flight.
- Requests on a single fid are serialized, so parallel reads over one open fid
  do not run concurrently (clients reading in parallel across separate fids do).
