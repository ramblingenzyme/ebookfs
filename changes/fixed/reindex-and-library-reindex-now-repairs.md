---
bump: patch
---
`-reindex` (and `Library.Reindex`) now repairs a damaged or incomplete index by discarding it and rebuilding from the files, where before it failed until `.index.db` was deleted by hand.
