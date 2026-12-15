---
bump: patch
---
plan9port tools, such as `9p` and `9pfuse`, no longer fail at random with "newfid already in use" when they send several requests over one connection at once.
