---
status: accepted
date: 2026-05-19
---

# No built-in "browse and download from the device" feature for Kobo

## Context and Problem Statement

A user away from home might want to push a book to their e-reader. The question
is whether to build a network interface running on the device itself.

## Considered Options

- Built-in browse-and-download from the Kobo over WiFi
- No such feature; syncing remains the client's job

## Decision Outcome

No built-in feature. This solves a problem ("I'm out and want a book on my
e-reader") that doesn't come up often enough to justify a second, always-on
network interface running on the device itself.

### Consequences

The device is a passive consumer. It never phones back to the server.
