---
status: accepted
date: 2026-12-15
---

# The library only removes files it created

## Context and Problem Statement

Open sweeps up what an earlier run left behind: staged uploads and hook
scratch directories in the inbox temp directory, temp files a crashed write
left in a book directory, and `.trash/`. `inbox_temp` is a config setting, so
that directory may hold other files, or be the library root itself. The
question is what a sweep may delete.

## Considered Options

- Treat each swept directory as the library's own and empty it
- Remove only entries whose names the library mints, and leave the rest

## Decision Outcome

Remove only what the library names. Emptying the directory is simpler and
also clears leftovers whose names have changed between releases, but it turns
a config mistake into data loss: with `inbox_temp` set to the library root,
emptying it deletes every book. A name the library did not mint is no evidence
that the library owns the file.

### Consequences

A writer that mints a new temp name must add its pattern to the sweep, or its
leftovers stay until someone removes them by hand. A release that renames a
prefix keeps sweeping the old one, as the inbox sweep still takes `*.epub`
from releases before `upload-*`.

`.trash/` is emptied whole, since the library names that directory and nothing
else writes into it.
