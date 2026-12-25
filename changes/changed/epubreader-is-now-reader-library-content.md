---
bump: major
---
**`EpubReader` is now `Reader`.** `Library.Content` and the hooks' `openFile` return it, `Book.EpubPath()` and `Book.EpubSize()` are now `Path()` and `Size()`, and a reader's errors match `library.ErrClosed` and `library.ErrNoCover` rather than the `pkg/epub` values.
