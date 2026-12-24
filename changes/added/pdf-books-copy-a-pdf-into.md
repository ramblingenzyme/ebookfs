---
bump: minor
---
**PDF books.** Copy a PDF into `inbox/` and it is stored, edited, searched, served over OPDS and synced with KOReader as an epub is. Edits are written into the PDF's own metadata, where calibre and other tools read them. A PDF with no title takes the name of the file you copied in, so `go-manual.pdf` is added as "go-manual". An encrypted PDF is refused. A signed PDF can be added if it has a title, but only its tags, status and rating can be changed. PDF covers are not supported. `library.FormatPDF` names the format.
