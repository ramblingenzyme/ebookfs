---
bump: minor
---
**Error sentinels in `pkg/epub` and `pkg/pdf`.** A refused edit wraps `ErrUneditable` when the file blocks it or `ErrInvalidValue` when the value cannot be written, and `pkg/epub` uses `ErrTooLarge` for an over-limit entry, so match them with `errors.Is` instead of the error text.
