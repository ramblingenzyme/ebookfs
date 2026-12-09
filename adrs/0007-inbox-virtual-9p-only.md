---
status: accepted
date: 2026-04-29
---

# `inbox/` only exists as a virtual 9P folder, not a real directory on disk

## Context and Problem Statement

New books arrive by file upload. The question is how to detect a completed
write and where to receive the file.

## Considered Options

- A real directory watched with fsnotify/inotify
- A synthetic 9P directory where `Tclunk` (close) is the completion signal

## Decision Outcome

Synthetic 9P directory only. Closing the file you wrote is the clear moment
the write is considered finished, so there's no need to watch the filesystem
for changes or worry about half-written files being picked up early.

### Consequences

Any error ingesting the book is reported straight back to whoever wrote the
file. No fsnotify dependency. Drops the need for a real temporary directory on
disk.
