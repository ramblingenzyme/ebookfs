---
status: accepted
date: 2026-12-08
---

# Refuse to edit a signed or certified PDF

## Context and Problem Statement

An incremental update leaves a signature's signed bytes intact, so the
signature still verifies. But validators then report the document as modified
after signing, and a certification (catalog `Perms`) can forbid the change
outright.

## Considered Options

- Allow the edit (signature still validates byte-for-byte)
- Check what each signature covers, edit if the target is outside
- Refuse on the mere presence of `SigFlags` or `Perms`

## Decision Outcome

Refuse on presence. As with ADR-0023, the check is presence, not an analysis
of what each signature permits. That over-refuses a book that will not turn up
in a personal library.

Encrypted PDFs are refused at `Open` rather than at `Save`. Without the key
their dictionary strings are ciphertext, and reporting those as a title would be
worse than reporting nothing.

### Consequences

Reading is unaffected. Signed or certified PDFs cannot be edited by ebookfs.
