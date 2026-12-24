---
bump: patch
---
A `title:` query in the 9P `search/` view ignores case in ASCII letters only, as the same query does elsewhere. Before, `title:émile` also found "Émile".
