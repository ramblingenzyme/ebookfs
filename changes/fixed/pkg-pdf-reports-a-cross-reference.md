---
bump: patch
---
`pkg/pdf` reports a cross-reference stream with an unsupported filter, such as `LZWDecode`, as `ErrNotPDF`, like every other unreadable file structure. Before, `errors.Is(err, pdf.ErrNotPDF)` was false for it.
