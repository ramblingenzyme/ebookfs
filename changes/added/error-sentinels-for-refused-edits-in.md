---
bump: minor
---
**Error sentinels in `pkg/epub` and `pkg/pdf`.** A refused edit wraps `ErrUneditable` when the file blocks it, such as a signature or encryption, and `ErrInvalidValue` when the caller's value cannot be written. `pkg/epub` wraps `ErrTooLarge` for an entry over its size limit. Match them with `errors.Is` instead of the error text.
