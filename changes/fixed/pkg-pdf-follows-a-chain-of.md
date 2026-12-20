---
bump: patch
---
`pkg/pdf` follows a chain of up to 32 references, as its limit says. Before, a chain of exactly 32 failed to open with "references nested deeper than 32".
