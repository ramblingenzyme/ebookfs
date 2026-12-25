---
bump: minor
---
Library directory names follow FAT's rules, as book file names already did, so a library copies whole onto a USB stick or SD card; a forbidden character such as `:` or `?` becomes `-`, and existing directories are renamed on the first startup after upgrading. Names served over 9P are unchanged.
