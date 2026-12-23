---
bump: major
---
**`Hook.PreCommit` takes a second argument, `optional []Field`.** It lists the fields the book's format can write beyond the core ones, such as `library.FieldSortTitle` and `library.FieldRights`. Setting an optional field that is not listed fails the ingest, so check the list first. Every field is listed for an epub. `Library.OptionalFields` returns the same list for any format.
