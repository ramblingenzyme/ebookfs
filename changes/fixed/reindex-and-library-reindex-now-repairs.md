---
bump: patch
---
`-reindex` (and `Library.Reindex`) now repairs an index whose tables are damaged or missing. It discards the whole index and rebuilds it from the files, where before it failed until `.index.db` was deleted by hand.
