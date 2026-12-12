---
bump: major
---
**The `opf` file in each book's 9P directory.** The raw package document, served live from the epub, is gone from the namespace; run the `opf` command on the epub instead. The OPF's stored uncompressed size is dropped with it. The index schema version is bumped, so the first startup after upgrading reindexes.
