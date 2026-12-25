---
bump: patch
---
Editing an epub or CBZ whose folder entries are compressed no longer fails with "zip: write to directory", a fault that refused and lost every edit to such a file. `pkg/epub` and `pkg/cbz` save these files too.
