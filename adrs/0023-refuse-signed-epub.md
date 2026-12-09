---
status: accepted
date: 2026-08-24
---

# Refuse to edit a signed epub, without checking what the signature covers

## Context and Problem Statement

`META-INF/signatures.xml` (§4.2.6.3.6) holds signatures naming by URL the
files they cover. There is no key here to re-sign with, so any rewrite of the
OPF, the NCX, the cover image or the cover page may silently invalidate a
signature.

## Considered Options

- Parse the `Signature` elements and refuse only when a replaced entry is
  covered (precise check)
- Refuse any edit on a signed epub (presence check)
- Allow the edit and let the signature break

## Decision Outcome

Refuse on the file's mere presence. The precise check commits to xmldsig
detail this codebase would otherwise never have an opinion about: references
live in both `SignedInfo` and `Object/Manifest`, and transforms change what is
covered. Presence over-refuses rather than under-detects, and costs an edit
only on a book that will not turn up. A signed epub comes from institutional
distribution, where it is DRM-encrypted too and already refused.

### Consequences

Reading a signed book is unaffected. Revisit if a real book is ever refused
for nothing.
