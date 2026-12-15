---
bump: patch
---
A write over 9P larger than a file's limit no longer replaces the value with the part that fit. A field, cover, `ctl` command or search query written past its limit is now refused whole and keeps its old value, where before a 2 MiB description was saved cut to about 1 MiB and an overlong `ctl` line ran cut short.
