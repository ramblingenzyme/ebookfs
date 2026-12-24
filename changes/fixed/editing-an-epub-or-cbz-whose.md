---
bump: patch
---
Editing an epub or CBZ whose folder entries are compressed no longer fails with "zip: write to directory". Some tools write epubs this way, and every edit to one was refused and lost, including its title, authors and cover. `pkg/epub` and `pkg/cbz` can save these files too.
