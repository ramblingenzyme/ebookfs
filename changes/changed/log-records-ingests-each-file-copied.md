---
bump: minor
---
**`log` records ingests and failed edits.** Each file copied into `inbox/` gets a line naming the id it was added under or the reason it was refused, and a failed metadata or cover edit gets one with the book's id, the file written and the error, since a mount reports success either way. These and `ctl` commands share the last 100 entries.
