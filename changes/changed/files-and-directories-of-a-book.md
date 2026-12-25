---
bump: patch
---
Files and directories of a book served over 9P carry the time the book was last modified and a version that rises each time it is edited. Before, they carried the server's start time and every file reported version 0, so a client that caches files had no signal for when to fetch them again.
