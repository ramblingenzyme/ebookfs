---
bump: patch
---
Saving metadata to an epub no longer makes the file readable only by its owner; it keeps its mode, as a PDF already did, where `pkg/epub` used to force 0600 on every rewrite.
