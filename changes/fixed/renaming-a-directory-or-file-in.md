---
bump: patch
---
Renaming a directory or file in the 9P tree, or changing its mode, is refused. Before, `mv by-tag/sf by-tag/sci-fi` appeared to work and changed the listing until the server restarted, without changing any book's tags. Use `rename-tag` and the other `ctl` commands. An upload in `inbox/` still accepts a mode and a length, so `cp -p` and `rsync --inplace` work.
