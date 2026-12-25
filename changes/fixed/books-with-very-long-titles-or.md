---
bump: patch
---
**Books with very long titles or author lists.** Adding such a book, or editing one to a longer title, failed with "file name too long"; each directory and file name the library writes is now cut to 255 bytes, keeping the book id and extension.
