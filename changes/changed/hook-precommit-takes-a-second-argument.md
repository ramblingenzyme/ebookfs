---
bump: major
---
**`Hook.PreCommit` takes a second argument, `optional []Field`.** It lists the fields the book's format can write beyond the core ones, such as `library.FieldSortTitle`; setting an optional field not on the list fails the ingest, so check it first. `Library.OptionalFields` returns the same list for any format.
