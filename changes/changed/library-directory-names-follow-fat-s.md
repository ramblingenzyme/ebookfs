---
bump: minor
---
Library directory names follow FAT's rules, as book file names already did, so a library copies whole onto a USB stick or SD card. A character FAT forbids, such as `:` or `?`, becomes `-` in an author or title directory. Existing directories are renamed on the first startup after upgrading, since that startup reindexes. Names served over 9P are unchanged.
