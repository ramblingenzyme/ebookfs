---
bump: patch
---
`pkg/epub` ignores package document and NCX elements from other namespaces, as its README already said it did. An element with the right name in a foreign namespace, such as `<x:meta name="calibre:series">` or a look-alike manifest `<x:item>`, used to be read as the real one, giving a book a series it does not have or a cover that does not exist, and edits could land on it. A file that leaves the OPF or NCX namespace undeclared still opens.
