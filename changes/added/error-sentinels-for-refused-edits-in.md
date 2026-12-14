---
bump: minor
---
**Error sentinels for refused edits in `pkg/epub` and `pkg/pdf`.** A refusal wraps `ErrUneditable` when the file itself prevents the edit, such as a signature, an encrypted entry or an unreadable XMP packet, and `ErrInvalidValue` when a value the caller passed cannot be written, so callers can tell the two apart with `errors.Is` instead of matching error text. `pkg/epub` also wraps `ErrTooLarge` when an entry or the package document is over its size limit.
