---
bump: patch
---
`pkg/pdf` opens a PDF padded with null bytes after its final `%%EOF`. Before, opening it failed with "no startxref".
