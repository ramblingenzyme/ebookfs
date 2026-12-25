---
bump: minor
---
**`log` records ingests and failed edits.** Each file copied into `inbox/` gets a line in the 9P `log` file, with the id it was added under or the reason it was refused, such as an unrecognized format. An upload cut off partway is recorded too. An edit to a book's metadata or cover that fails gets a line with the book's id, the file written and the error. A mount reports success for both kinds of failure, so `log` is where to look when a copy or an edit had no effect. All of these and `ctl` commands share the last 100 entries.
