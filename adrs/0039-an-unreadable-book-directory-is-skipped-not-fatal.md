---
status: accepted
date: 2026-12-15
---

# An unreadable book directory is skipped, not fatal

## Context and Problem Statement

A walk of the library can meet a book directory it cannot read, most often
through a permission change made outside ebookfs. The directory may hold a
book, but the walk cannot tell, since checking for `meta.toml` fails with
EACCES. Every startup walks the library to check for drift, and every reindex
walks it again. The question is whether one such directory stops the library
from opening.

## Considered Options

- Fail the walk, so the library refuses to open until the directory is fixed
- Skip the directory with a warning, and open the rest of the library
- Skip the directory but keep its book in the index as unreadable

## Decision Outcome

Skip the directory with a warning. Failing the walk keeps the book from
dropping out of the index, but it takes every other book offline over one bad
permission, and a server that will not start gives less to go on than a log
line naming the directory. Keeping the book indexed as unreadable avoids both
costs, but it needs a new state the index and every view would have to handle,
for a case a permission fix resolves.

An unreadable library root still fails the walk, since nothing under it can
be read.

### Consequences

While its directory is unreadable, the book is missing from 9P, OPDS and
kosync. A directory turning unreadable changes the count the drift check
compares, so the next startup reindexes without the book. Fixing the
permission changes it back, and the startup after that reindexes it in again.

The book's id is not reused while it is missing, since the id sequence
resumes past the store's own record as well as every id on disk
(adrs/0029-ids-never-reused.md).

The warning is the only sign that a book is missing. A user who does not read
the log sees a smaller library.
