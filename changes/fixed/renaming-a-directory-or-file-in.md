---
bump: patch
---
Renaming a directory or file in the 9P tree, or changing its mode, is now refused; before, it appeared to work until the next restart without changing any book's tags, so use `rename-tag` and the other `ctl` commands. An upload in `inbox/` still accepts a mode and length, so `cp -p` and `rsync --inplace` work.
