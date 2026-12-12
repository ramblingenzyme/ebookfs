---
status: superseded by [ADR-0028](0028-remove-reader-view.md)
date: 2026-05-19
---

# Sync to e-readers via USB/rsync, not cloud sync

## Context and Problem Statement

Books need to get onto e-readers. The question is who owns the transfer.

## Considered Options

- Cloud sync (Google Drive, Dropbox, etc.)
- USB/rsync from a `reader/` directory on the server

## Decision Outcome

USB/rsync. Keeps every part of the pipeline self-hosted, with no dependency on
a third-party sync service. The `reader/` view is just a folder to rsync or
copy from. Getting the files onto the device is up to the client.

### Consequences

The server exposes a `reader/` directory. Devices sync by mounting or pulling
that folder.
