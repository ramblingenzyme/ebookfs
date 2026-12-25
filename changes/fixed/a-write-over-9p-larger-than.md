---
bump: patch
---
A write over 9P larger than a file's limit is now refused whole and keeps its old value, rather than being cut to the part that fit.
