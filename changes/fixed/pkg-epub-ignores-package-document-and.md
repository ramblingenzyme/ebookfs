---
bump: patch
---
`pkg/epub` ignores package document and NCX elements from other namespaces, as its README already said it did; a look-alike element in a foreign namespace used to be read as the real one, giving a book a series or cover it does not have.
