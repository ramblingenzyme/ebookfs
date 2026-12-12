---
bump: major
---
**`EpubReader` is now `Reader`.** `Library.Content` and the hooks' `openFile` return it, and it has no `OPF()` method. `Book.EpubPath()` and `Book.EpubSize()` are now `Path()` and `Size()`. Match a reader's errors against `library.ErrClosed` and `library.ErrNoCover`, not the `pkg/epub` values.
