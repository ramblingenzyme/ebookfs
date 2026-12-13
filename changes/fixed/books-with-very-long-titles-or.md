---
bump: patch
---
**Books with very long titles or author lists.** Adding such a book failed with "file name too long", and so did an edit that lengthened a title. The failed edit also left the old title showing until the next restart. Each directory and file name the library writes is now cut to 255 bytes, keeping the book id and file extension.
