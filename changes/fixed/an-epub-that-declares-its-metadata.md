---
bump: patch
---
`pkg/epub` opens two malformed epubs it used to refuse: one whose metadata is UTF-8 but labelled Latin-1 or Windows-1252, and one whose `container.xml` gives the package document the wrong media type.
