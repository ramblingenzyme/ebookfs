---
bump: patch
---
`pkg/epub` opens an epub whose `container.xml` gives the package document the wrong media type, as long as the path it names exists. Before, opening it failed with "no package rootfile".
